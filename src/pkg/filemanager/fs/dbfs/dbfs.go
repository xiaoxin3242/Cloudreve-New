package dbfs

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path"
	"path/filepath"
	"sync"
	"time"

	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/cache"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/encrypt"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/eventhub"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/lock"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/logging"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/setting"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/gofrs/uuid"
	"github.com/samber/lo"
	"golang.org/x/tools/container/intsets"
)

const (
	ContextHintHeader         = constants.CrHeaderPrefix + "Context-Hint"
	NavigatorStateCachePrefix = "navigator_state_"
	ContextHintTTL            = 5 * 60 // 5 minutes

	folderSummaryCachePrefix = "folder_summary_"
	defaultPageSize          = 100
)

type (
	ContextHintCtxKey      struct{}
	PurchaseTicketCtxKey   struct{}
	ByPassOwnerCheckCtxKey struct{}
)

func NewDatabaseFS(u *ent.User, fileClient inventory.FileClient, shareClient inventory.ShareClient,
	l logging.Logger, ls lock.LockSystem, settingClient setting.Provider,
	storagePolicyClient inventory.StoragePolicyClient, hasher hashid.Encoder, userClient inventory.UserClient,
	cache, stateKv cache.Driver, directLinkClient inventory.DirectLinkClient, encryptorFactory encrypt.CryptorFactory,
	eventHub eventhub.EventHub, groupPolicyClient inventory.GroupPolicyClient, vasClient inventory.VASClient) fs.FileSystem {
	return NewDatabaseFSWithACL(u, fileClient, shareClient, l, ls, settingClient, storagePolicyClient, hasher,
		userClient, cache, stateKv, directLinkClient, encryptorFactory, eventHub, groupPolicyClient, vasClient, nil, nil)
}

// NewDatabaseFSWithACL creates a DBFS instance with fine grained share and file
// permission clients attached.
func NewDatabaseFSWithACL(u *ent.User, fileClient inventory.FileClient, shareClient inventory.ShareClient,
	l logging.Logger, ls lock.LockSystem, settingClient setting.Provider,
	storagePolicyClient inventory.StoragePolicyClient, hasher hashid.Encoder, userClient inventory.UserClient,
	cache, stateKv cache.Driver, directLinkClient inventory.DirectLinkClient, encryptorFactory encrypt.CryptorFactory,
	eventHub eventhub.EventHub, groupPolicyClient inventory.GroupPolicyClient, vasClient inventory.VASClient,
	shareACLClient inventory.ShareACLClient, filePermissionClient inventory.FilePermissionClient) fs.FileSystem {
	return &DBFS{
		user:                 u,
		navigators:           make(map[string]Navigator),
		fileClient:           fileClient,
		shareClient:          shareClient,
		l:                    l,
		ls:                   ls,
		settingClient:        settingClient,
		storagePolicyClient:  storagePolicyClient,
		hasher:               hasher,
		userClient:           userClient,
		cache:                cache,
		stateKv:              stateKv,
		directLinkClient:     directLinkClient,
		encryptorFactory:     encryptorFactory,
		eventHub:             eventHub,
		groupPolicyClient:    groupPolicyClient,
		vasClient:            vasClient,
		shareACLClient:       shareACLClient,
		filePermissionClient: filePermissionClient,
	}
}

type DBFS struct {
	user                 *ent.User
	navigators           map[string]Navigator
	fileClient           inventory.FileClient
	userClient           inventory.UserClient
	storagePolicyClient  inventory.StoragePolicyClient
	shareClient          inventory.ShareClient
	directLinkClient     inventory.DirectLinkClient
	l                    logging.Logger
	ls                   lock.LockSystem
	settingClient        setting.Provider
	hasher               hashid.Encoder
	cache                cache.Driver
	stateKv              cache.Driver
	mu                   sync.Mutex
	encryptorFactory     encrypt.CryptorFactory
	eventHub             eventhub.EventHub
	groupPolicyClient    inventory.GroupPolicyClient
	vasClient            inventory.VASClient
	shareACLClient       inventory.ShareACLClient
	filePermissionClient inventory.FilePermissionClient
}

func (f *DBFS) Recycle() {
	for _, navigator := range f.navigators {
		navigator.Recycle()
	}
}

func (f *DBFS) GetEntity(ctx context.Context, entityID int) (fs.Entity, error) {
	if entityID == 0 {
		return fs.NewEmptyEntity(f.user), nil
	}

	// The creator relation is loaded so callers enforcing per-owner rules
	// (for example the real-name download guard) can resolve the owner.
	ctx = context.WithValue(ctx, inventory.LoadEntityUser{}, true)
	entity, err := f.fileClient.GetEntityByID(ctx, entityID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, fs.ErrEntityNotExist
		}
		return nil, fmt.Errorf("failed to get entity: %w", err)
	}

	return fs.NewEntity(entity), nil
}

func (f *DBFS) List(ctx context.Context, path *fs.URI, opts ...fs.Option) (fs.File, *fs.ListFileResult, error) {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	// Get navigator
	navigator, err := f.getNavigator(ctx, path, NavigatorCapabilityListChildren)
	if err != nil {
		return nil, nil, err
	}

	searchParams := path.SearchParameters()
	isSearching := searchParams != nil

	parent, err := f.getFileByPath(ctx, navigator, path)
	if err != nil {
		return nil, nil, fmt.Errorf("parent not exist: %w", err)
	}

	pageSize := 0
	orderDirection := ""
	orderBy := ""

	view := navigator.GetView(ctx, parent)
	if view != nil {
		pageSize = view.PageSize
		orderDirection = view.OrderDirection
		orderBy = view.Order
	}

	if o.PageSize > 0 {
		pageSize = o.PageSize
	}
	if o.OrderDirection != "" {
		orderDirection = o.OrderDirection
	}
	if o.OrderBy != "" {
		orderBy = o.OrderBy
	}

	// Validate pagination args
	props := navigator.Capabilities(isSearching)
	if pageSize > props.MaxPageSize {
		pageSize = props.MaxPageSize
	} else if pageSize == 0 {
		pageSize = defaultPageSize
	}

	if view != nil {
		view.PageSize = pageSize
		view.OrderDirection = orderDirection
		view.Order = orderBy
	}

	var hintId *uuid.UUID
	if o.generateContextHint {
		newHintId := uuid.Must(uuid.NewV4())
		hintId = &newHintId
	}

	if o.loadFilePublicMetadata {
		ctx = context.WithValue(ctx, inventory.LoadFilePublicMetadata{}, true)
	}
	if o.loadFileShareIfOwned && parent != nil && parent.OwnerID() == f.user.ID {
		ctx = context.WithValue(ctx, inventory.LoadFileShare{}, true)
	}

	var streamCallback func([]*File)
	if o.streamListResponseCallback != nil {
		streamCallback = func(files []*File) {
			o.streamListResponseCallback(parent, lo.Map(files, func(item *File, index int) fs.File {
				return item
			}))
		}
	}

	children, err := navigator.Children(ctx, parent, &ListArgs{
		Page: &inventory.PaginationArgs{
			Page:                o.FsOption.Page,
			PageSize:            pageSize,
			OrderBy:             orderBy,
			Order:               inventory.OrderDirection(orderDirection),
			UseCursorPagination: o.useCursorPagination,
			PageToken:           o.pageToken,
		},
		Search:         searchParams,
		StreamCallback: streamCallback,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get children: %w", err)
	}

	var storagePolicy *ent.StoragePolicy
	if parent != nil {
		if policyID := parent.PolicyID(); policyID > 0 {
			storagePolicy, err = f.storagePolicyClient.GetPolicyByID(ctx, policyID)
			if err != nil {
				f.l.Warning("Failed to get folder storage policy %d: %v", policyID, err)
			}
			// 文件夹策略可能已被移出用户组：此时不能再展示它，否则界面显示的
			// 与实际上传落点会不一致（上传已经会自动降级）。
			if storagePolicy != nil &&
				!f.policySelectableByGroup(ctx, parent.Owner().Edges.Group, storagePolicy.ID) {
				storagePolicy = nil
			}
		}
		if storagePolicy == nil {
			storagePolicy, err = f.getPreferredPolicy(ctx, parent)
			if err != nil {
				f.l.Warning("Failed to get preferred policy: %v", err)
			}
		}
		// 负载均衡策略必须解析成实际子策略再返回：前端要按子策略的实现发起
		// 直传，否则它只会看到一个无法识别的 load_balance 类型。
		if storagePolicy != nil {
			if resolved, resolveErr := f.resolvePolicy(ctx, storagePolicy, 0); resolveErr == nil {
				storagePolicy = resolved
			}
		}
	}

	return parent, &fs.ListFileResult{
		Files: lo.Map(children.Files, func(item *File, index int) fs.File {
			return item
		}),
		Props:                 props,
		Pagination:            children.Pagination,
		ContextHint:           hintId,
		RecursionLimitReached: children.RecursionLimitReached,
		MixedType:             children.MixedType,
		SingleFileView:        children.SingleFileView,
		Parent:                parent,
		StoragePolicy:         storagePolicy,
		View:                  view,
	}, nil
}

func (f *DBFS) Capacity(ctx context.Context, u *ent.User) (*fs.Capacity, error) {
	// First, get user's available storage packs
	var (
		res = &fs.Capacity{}
	)

	requesterGroup, err := u.Edges.GroupOrErr()
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get user's group", err)
	}

	res.Used = f.user.Storage
	res.Total = requesterGroup.MaxStorage
	if f.vasClient != nil {
		// Capacity may be called while a transaction is already in progress
		// (e.g. copy/move validation). With SQLite the pool is limited to a
		// single connection, so querying through the non-transaction client
		// would wait forever on the connection held by the open transaction.
		vasClient := f.vasClient
		if txVasClient, tx := inventory.InheritTx(ctx, vasClient); tx != nil {
			vasClient = txVasClient
		}

		packSize, err := vasClient.TotalStoragePackSize(ctx, u.ID, time.Now())
		if err != nil {
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to get user's storage packs", err)
		}
		res.StoragePackSize = packSize
		res.Total += packSize
	}
	return res, nil
}

func (f *DBFS) CreateEntity(ctx context.Context, file fs.File, policy *ent.StoragePolicy,
	entityType types.EntityType, req *fs.UploadRequest, opts ...fs.Option) (fs.Entity, error) {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	// If uploader specified previous latest version ID (etag), we should check if it's still valid.
	if o.previousVersion != "" {
		entityId, err := f.hasher.Decode(o.previousVersion, hashid.EntityID)
		if err != nil {
			return nil, serializer.NewError(serializer.CodeParamErr, "Unknown version ID", err)
		}

		entities, err := file.(*File).Model.Edges.EntitiesOrErr()
		if err != nil || entities == nil {
			return nil, fmt.Errorf("create entity: previous entities not load")
		}

		// File is stale during edit if the latest entity is not the same as the one specified by uploader.
		if e := file.PrimaryEntity(); e == nil || e.ID() != entityId {
			return nil, fs.ErrStaleVersion
		}
	}

	fc, tx, ctx, err := inventory.WithTx(ctx, f.fileClient)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to start transaction", err)
	}

	fileModel := file.(*File).Model
	if o.removeStaleEntities {
		storageDiff, err := fc.RemoveStaleEntities(ctx, fileModel)
		if err != nil {
			_ = inventory.Rollback(tx)
			return nil, serializer.NewError(serializer.CodeDBError, "Failed to remove stale entities", err)
		}

		tx.AppendStorageDiff(storageDiff)
	}

	entity, storageDiff, err := fc.CreateEntity(ctx, fileModel, &inventory.EntityParameters{
		OwnerID:         file.(*File).Owner().ID,
		EntityType:      entityType,
		StoragePolicyID: policy.ID,
		Source:          req.Props.SavePath,
		Size:            req.Props.Size,
		UploadSessionID: uuid.FromStringOrNil(o.UploadRequest.Props.UploadSessionID),
		EncryptMetadata: o.encryptMetadata,
	})
	if err != nil {
		_ = inventory.Rollback(tx)

		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create entity", err)
	}
	tx.AppendStorageDiff(storageDiff)

	if err := inventory.CommitWithStorageDiff(ctx, tx, f.l, f.userClient); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to commit create change", err)
	}

	return fs.NewEntity(entity), nil
}

func (f *DBFS) SharedAddressTranslation(ctx context.Context, path *fs.URI, opts ...fs.Option) (fs.File, *fs.URI, error) {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	// Get navigator
	navigator, err := f.getNavigator(ctx, path, o.requiredCapabilities...)
	if err != nil {
		return nil, nil, err
	}

	ctx = context.WithValue(ctx, inventory.LoadFilePublicMetadata{}, true)
	if o.loadFileEntities {
		ctx = context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	}

	uriTranslation := func(target *File, rebase bool) (fs.File, *fs.URI, error) {
		// Translate shared address to real address
		metadata := target.Metadata()
		if metadata == nil {
			if err := f.fileClient.QueryMetadata(ctx, target.Model); err != nil {
				return nil, nil, fmt.Errorf("failed to query metadata: %w", err)
			}
			metadata = target.Metadata()
		}
		redirect, ok := metadata[MetadataSharedRedirect]
		if !ok {
			return nil, nil, fmt.Errorf("missing metadata %s in symbolic folder %s", MetadataSharedRedirect, path)
		}

		redirectUri, err := fs.NewUriFromString(redirect)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid redirect uri %s in symbolic folder %s", redirect, path)
		}
		newUri := redirectUri
		if rebase {
			newUri = redirectUri.Rebase(path, target.Uri(false))
		}
		return f.SharedAddressTranslation(ctx, newUri, opts...)
	}

	target, err := f.getFileByPath(ctx, navigator, path)
	if err != nil {
		if errors.Is(err, ErrSymbolicFolderFound) && target.Type() == types.FileTypeFolder {
			return uriTranslation(target, true)
		}

		if !ent.IsNotFound(err) {
			return nil, nil, fmt.Errorf("failed to get target file: %w", err)
		}

		// Request URI does not exist, return most recent ancestor
		return target, path, err
	}

	if target.IsSymbolic() {
		return uriTranslation(target, false)
	}

	return target, path, nil
}

func (f *DBFS) Get(ctx context.Context, path *fs.URI, opts ...fs.Option) (fs.File, error) {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	// Get navigator
	navigator, err := f.getNavigator(ctx, path, o.requiredCapabilities...)
	if err != nil {
		return nil, err
	}

	if o.loadFilePublicMetadata || o.extendedInfo {
		ctx = context.WithValue(ctx, inventory.LoadFilePublicMetadata{}, true)
	}

	if o.loadFileEntities || o.extendedInfo || o.loadFolderSummary {
		ctx = context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	}

	if o.extendedInfo {
		ctx = context.WithValue(ctx, inventory.LoadFileDirectLink{}, true)
	}

	if o.loadFileShareIfOwned {
		ctx = context.WithValue(ctx, inventory.LoadFileShare{}, true)
	}

	if o.loadEntityUser {
		ctx = context.WithValue(ctx, inventory.LoadEntityUser{}, true)
	}

	// Get target file
	target, err := f.getFileByPath(ctx, navigator, path)
	if err != nil {
		return nil, fmt.Errorf("failed to get target file: %w", err)
	}

	if o.notRoot && (target == nil || target.IsRootFolder()) {
		return nil, fs.ErrNotSupportedAction.WithError(fmt.Errorf("cannot operate root file"))
	}

	if o.extendedInfo && target != nil {
		extendedInfo := &fs.FileExtendedInfo{
			StorageUsed:           target.SizeUsed(),
			EntityStoragePolicies: make(map[int]*ent.StoragePolicy),
		}

		if f.user.ID == target.OwnerID() {
			extendedInfo.DirectLinks = target.Model.Edges.DirectLinks
		}

		policyID := target.PolicyID()
		if policyID > 0 {
			policy, err := f.storagePolicyClient.GetPolicyByID(ctx, policyID)
			if err == nil {
				extendedInfo.StoragePolicy = policy
			}
		}

		target.FileExtendedInfo = extendedInfo
		if f.filePermissionClient != nil && target.OwnerID() == f.user.ID {
			setting, exists, permissionErr := f.filePermissionClient.Get(ctx, target.ID())
			if permissionErr == nil && exists {
				extendedInfo.Permissions = setting
			}
		}
		if target.OwnerID() == f.user.ID || f.user.Edges.Group.Permissions.Enabled(int(types.GroupPermissionIsAdmin)) {
			target.FileExtendedInfo.Shares = target.Model.Edges.Shares
			if target.Model.Props != nil {
				target.FileExtendedInfo.View = target.Model.Props.View
			}
		}

		entities := target.Entities()
		for _, entity := range entities {
			if _, ok := extendedInfo.EntityStoragePolicies[entity.PolicyID()]; !ok {
				policy, err := f.storagePolicyClient.GetPolicyByID(ctx, entity.PolicyID())
				if err != nil {
					return nil, fmt.Errorf("failed to get policy: %w", err)
				}

				extendedInfo.EntityStoragePolicies[entity.PolicyID()] = policy
			}
		}
	}

	// Calculate folder summary if requested
	if o.loadFolderSummary && target != nil && target.Type() == types.FileTypeFolder {
		if _, ok := ctx.Value(ByPassOwnerCheckCtxKey{}).(bool); !ok && target.OwnerID() != f.user.ID {
			return nil, fs.ErrOwnerOnly
		}

		// first, try to load from cache
		summary, ok := f.cache.Get(fmt.Sprintf("%s%d", folderSummaryCachePrefix, target.ID()))
		if ok {
			summaryTyped := summary.(fs.FolderSummary)
			target.FileFolderSummary = &summaryTyped
		} else {
			// cache miss, walk the folder to get the summary
			newSummary := &fs.FolderSummary{Completed: true}
			if f.user.Edges.Group == nil {
				return nil, fmt.Errorf("user group not loaded")
			}
			limit := max(f.user.Edges.Group.Settings.MaxWalkedFiles, 1)

			// disable load metadata to speed up
			ctxWalk := context.WithValue(ctx, inventory.LoadFilePublicMetadata{}, false)
			if err := navigator.Walk(ctxWalk, []*File{target}, limit, intsets.MaxInt, func(files []*File, l int) error {
				for _, file := range files {
					if file.ID() == target.ID() {
						continue
					}
					if file.Type() == types.FileTypeFile {
						newSummary.Files++
					} else {
						newSummary.Folders++
					}

					newSummary.Size += file.SizeUsed()
				}
				return nil
			}); err != nil {
				if !errors.Is(err, ErrFileCountLimitedReached) {
					return nil, fmt.Errorf("failed to walk: %w", err)
				}

				newSummary.Completed = false
			}

			// cache the summary
			newSummary.CalculatedAt = time.Now()
			f.cache.Set(fmt.Sprintf("%s%d", folderSummaryCachePrefix, target.ID()), *newSummary, f.settingClient.FolderPropsCacheTTL(ctx))
			target.FileFolderSummary = newSummary
		}
	}

	if target == nil {
		return nil, fmt.Errorf("cannot get root file with nil root")
	}

	return target, nil
}

func (f *DBFS) CheckCapability(ctx context.Context, uri *fs.URI, opts ...fs.Option) error {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	// Get navigator
	_, err := f.getNavigator(ctx, uri, o.requiredCapabilities...)
	if err != nil {
		return err
	}

	return nil
}

func (f *DBFS) Walk(ctx context.Context, path *fs.URI, depth int, walk fs.WalkFunc, opts ...fs.Option) error {
	o := newDbfsOption()
	for _, opt := range opts {
		o.apply(opt)
	}

	if o.loadFilePublicMetadata {
		ctx = context.WithValue(ctx, inventory.LoadFilePublicMetadata{}, true)
	}

	if o.loadFileEntities {
		ctx = context.WithValue(ctx, inventory.LoadFileEntity{}, true)
	}

	// Get navigator
	navigator, err := f.getNavigator(ctx, path, o.requiredCapabilities...)
	if err != nil {
		return err
	}

	target, err := f.getFileByPath(ctx, navigator, path)
	if err != nil {
		return err
	}

	// Require Read permission
	if _, ok := ctx.Value(ByPassOwnerCheckCtxKey{}).(bool); !ok && target.OwnerID() != f.user.ID {
		return fs.ErrOwnerOnly
	}

	// Walk
	if f.user.Edges.Group == nil {
		return fmt.Errorf("user group not loaded")
	}
	limit := max(f.user.Edges.Group.Settings.MaxWalkedFiles, 1)

	if err := navigator.Walk(ctx, []*File{target}, limit, depth, func(files []*File, l int) error {
		for _, file := range files {
			if err := walk(file, l); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("failed to walk: %w", err)
	}

	return nil
}

func (f *DBFS) ExecuteNavigatorHooks(ctx context.Context, hookType fs.HookType, file fs.File) error {
	navigator, err := f.getNavigator(ctx, file.Uri(false))
	if err != nil {
		return err
	}

	if dbfsFile, ok := file.(*File); ok {
		return navigator.ExecuteHook(ctx, hookType, dbfsFile)
	}

	return nil
}

// createFile creates a file with given name and type under given parent folder
func (f *DBFS) createFile(ctx context.Context, parent *File, name string, fileType types.FileType, o *dbfsOption) (*File, error) {
	createFileArgs := &inventory.CreateFileParameters{
		FileType:            fileType,
		Name:                name,
		MetadataPrivateMask: make(map[string]bool),
		Metadata:            make(map[string]string),
		IsSymbolic:          o.isSymbolicLink,
	}

	if o.Metadata != nil {
		for k, v := range o.Metadata {
			createFileArgs.Metadata[k] = v
		}
	}

	if o.preferredStoragePolicy != nil {
		createFileArgs.StoragePolicyID = o.preferredStoragePolicy.ID
	} else {
		// get preferred storage policy
		policy, err := f.getPreferredPolicy(ctx, parent)
		if err != nil {
			return nil, err
		}

		createFileArgs.StoragePolicyID = policy.ID
	}

	if o.UploadRequest != nil {
		createFileArgs.EntityParameters = &inventory.EntityParameters{
			EntityType:      types.EntityTypeVersion,
			Source:          o.UploadRequest.Props.SavePath,
			Size:            o.UploadRequest.Props.Size,
			ModifiedAt:      o.UploadRequest.Props.LastModified,
			UploadSessionID: uuid.FromStringOrNil(o.UploadRequest.Props.UploadSessionID),
			Importing:       o.UploadRequest.ImportFrom != nil,
			EncryptMetadata: o.encryptMetadata,
		}
	}

	// Start transaction to create files
	fc, tx, ctx, err := inventory.WithTx(ctx, f.fileClient)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to start transaction", err)
	}

	file, entity, storageDiff, err := fc.CreateFile(ctx, parent.Model, createFileArgs)
	if err != nil {
		_ = inventory.Rollback(tx)
		if ent.IsConstraintError(err) {
			return nil, fs.ErrFileExisted.WithError(err)
		}

		// Some ent/driver errors stringify to an empty message, which used to
		// surface as the useless "Failed to create file: " with nothing after
		// the colon. Always include the concrete type and the offending file
		// name so the failure is diagnosable from the log alone.
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create file", fmt.Errorf("%s (type %T, name %q)", errorText(err), err, name))
	}

	tx.AppendStorageDiff(storageDiff)
	if err := inventory.CommitWithStorageDiff(ctx, tx, f.l, f.userClient); err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to commit create change", err)
	}

	file.SetEntities([]*ent.Entity{entity})
	newFile := newFile(parent, file)
	f.emitFileCreated(ctx, newFile)
	return newFile, nil
}

func (f *DBFS) generateEncryptMetadata(ctx context.Context, uploadRequest *fs.UploadRequest, policy *ent.StoragePolicy) (*types.EncryptMetadata, error) {
	relayEnabled := policy.Settings != nil && policy.Settings.Relay
	if (len(uploadRequest.Props.EncryptionSupported) > 0 && uploadRequest.Props.EncryptionSupported[0] == types.CipherAES256CTR) || relayEnabled {
		encryptor, err := f.encryptorFactory(types.CipherAES256CTR)
		if err != nil {
			return nil, fmt.Errorf("failed to get encryptor: %w", err)
		}

		return encryptor.GenerateMetadata(ctx)
	}

	return nil, nil
}

// getPreferredPolicy tries to get the preferred storage policy for the given file.
func (f *DBFS) getPreferredPolicy(ctx context.Context, file *File) (*ent.StoragePolicy, error) {
	ownerGroup := file.Owner().Edges.Group
	if ownerGroup == nil {
		return nil, fmt.Errorf("owner group not loaded")
	}

	// 文件夹显式切换过策略时优先沿用，但该策略必须仍在用户组可用范围内：
	// 管理员把存储策略从组里移除后，文件夹要自动降级，不能继续写入旧策略。
	if file.Model.StoragePolicyFiles > 0 {
		if policy, err := f.storagePolicyClient.GetPolicyByID(ctx, file.Model.StoragePolicyFiles); err == nil {
			if f.policySelectableByGroup(ctx, ownerGroup, policy.ID) {
				return f.resolvePolicy(ctx, policy, 0)
			}
		}
	}

	// Pro allows binding multiple storage policies to one group. When any
	// binding exists we pick one at random for each new entity.
	if f.groupPolicyClient != nil {
		// The preferred policy may be resolved while a file DB transaction is
		// already open. Reuse that transaction so SQLite does not wait for the
		// writer lock on a second connection.
		policyClient, _ := inventory.InheritTx(ctx, f.groupPolicyClient)
		if policyIDs, err := policyClient.ListGroupPolicies(ctx, ownerGroup.ID); err == nil && len(policyIDs) > 0 {
			candidates := make([]*ent.StoragePolicy, 0, len(policyIDs))
			for _, policyID := range policyIDs {
				policy, err := f.storagePolicyClient.GetPolicyByID(ctx, policyID)
				if err != nil {
					continue
				}
				candidates = append(candidates, policy)
			}

			if len(candidates) > 0 {
				return f.resolvePolicy(ctx, candidates[rand.IntN(len(candidates))], 0)
			}
		}
	}

	sc, _ := inventory.InheritTx(ctx, f.storagePolicyClient)
	groupPolicy, err := sc.GetByGroup(ctx, ownerGroup)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get available storage policies", err)
	}

	return f.resolvePolicy(ctx, groupPolicy, 0)
}

// policySelectableByGroup reports whether the policy is still usable by this
// group: either bound to the group directly, or a load balance child of a bound
// policy. Policies removed from the group must stop being honoured, otherwise an
// old folder keeps writing to a revoked storage backend.
func (f *DBFS) policySelectableByGroup(ctx context.Context, group *ent.Group, policyID int) bool {
	if policyID <= 0 || group == nil || f.groupPolicyClient == nil {
		return false
	}

	allowed, err := f.groupPolicyClient.ListGroupPolicies(ctx, group.ID)
	if err != nil {
		return false
	}
	if len(allowed) == 0 {
		p, err := f.storagePolicyClient.GetByGroup(ctx, group)
		if err != nil || p == nil {
			return false
		}
		return p.ID == policyID || f.isLoadBalanceTarget(ctx, p.ID, policyID)
	}

	for _, id := range allowed {
		if id == policyID || f.isLoadBalanceTarget(ctx, id, policyID) {
			return true
		}
	}
	return false
}

// policyAllowedForUpload reports whether the client supplied policy may be used
// as an upload destination. It must still be selectable by the owner group, so a
// crafted request cannot write to a policy the group no longer has access to.
func (f *DBFS) policyAllowedForUpload(ctx context.Context, ancestor *File, policyID int) bool {
	return f.policySelectableByGroup(ctx, ancestor.Owner().Edges.Group, policyID)
}

// isLoadBalanceTarget reports whether targetID is one of parentID's weighted
// children. parentID must itself be a load balance policy.
func (f *DBFS) isLoadBalanceTarget(ctx context.Context, parentID, targetID int) bool {
	if parentID <= 0 || f.groupPolicyClient == nil {
		return false
	}
	parent, err := f.storagePolicyClient.GetPolicyByID(ctx, parentID)
	if err != nil || parent == nil || parent.Type != types.PolicyTypeLoadBalance {
		return false
	}
	targets, err := f.groupPolicyClient.ListLoadBalanceTargets(ctx, parentID)
	if err != nil {
		return false
	}
	for _, target := range targets {
		if target.TargetPolicyID == targetID {
			return true
		}
	}
	return false
}

// resolvePolicy follows a load balance policy to one of its weighted targets.
func (f *DBFS) resolvePolicy(ctx context.Context, policy *ent.StoragePolicy, depth int) (*ent.StoragePolicy, error) {
	if policy == nil || policy.Type != types.PolicyTypeLoadBalance {
		return policy, nil
	}
	if depth >= 3 || f.groupPolicyClient == nil {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "Invalid load balance storage policy", nil)
	}

	policyClient, _ := inventory.InheritTx(ctx, f.groupPolicyClient)
	targets, err := policyClient.ListLoadBalanceTargets(ctx, policy.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get load balance targets", err)
	}
	if len(targets) == 0 {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "Load balance storage policy has no target", nil)
	}

	totalWeight := 0
	for _, target := range targets {
		if target.Weight > 0 {
			totalWeight += target.Weight
		}
	}
	if totalWeight <= 0 {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "Load balance storage policy has no valid weight", nil)
	}

	pick := rand.IntN(totalWeight)
	selected := targets[len(targets)-1]
	for _, target := range targets {
		weight := target.Weight
		if weight <= 0 {
			continue
		}
		if pick < weight {
			selected = target
			break
		}
		pick -= weight
	}

	targetPolicy, err := f.storagePolicyClient.GetPolicyByID(ctx, selected.TargetPolicyID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to get load balance target policy", err)
	}

	return f.resolvePolicy(ctx, targetPolicy, depth+1)
}

func (f *DBFS) getFileByPath(ctx context.Context, navigator Navigator, path *fs.URI) (*File, error) {
	file, err := navigator.To(ctx, path)
	if err != nil && errors.Is(err, ErrFsNotInitialized) {
		// Initialize file system for user if root folder does not exist.
		uid := path.ID(hashid.EncodeUserID(f.hasher, f.user.ID))
		uidInt, err := f.hasher.Decode(uid, hashid.UserID)
		if err != nil {
			return nil, fmt.Errorf("failed to decode user ID: %w", err)
		}

		if err := f.initFs(ctx, uidInt); err != nil {
			return nil, fmt.Errorf("failed to initialize file system: %w", err)
		}
		return navigator.To(ctx, path)
	}

	return file, err
}

// initFs initializes the file system for the user.
func (f *DBFS) initFs(ctx context.Context, uid int) error {
	f.l.Info("Initialize database file system for user %q", f.user.Email)
	root, err := f.fileClient.CreateFolder(ctx, nil,
		&inventory.CreateFolderParameters{
			Owner: uid,
			Name:  inventory.RootFolderName,
		})
	if err != nil {
		return fmt.Errorf("failed to create root folder: %w", err)
	}

	f.createDefaultShareShortcuts(ctx, root)
	return nil
}

// createDefaultShareShortcuts installs the administrator-configured share
// shortcuts in a new user's root folder. Failures are isolated so a stale
// share ID can never prevent the user's file system from being initialized.
func (f *DBFS) createDefaultShareShortcuts(ctx context.Context, root *ent.File) {
	shareIDs := f.settingClient.DefaultShareShortcuts(ctx)
	if len(shareIDs) == 0 {
		return
	}

	loadCtx := context.WithValue(ctx, inventory.LoadShareFile{}, true)
	loadCtx = context.WithValue(loadCtx, inventory.LoadShareUser{}, true)
	for _, shareID := range shareIDs {
		share, err := f.shareClient.GetByID(loadCtx, shareID)
		if err != nil {
			f.l.Warning("Skip unavailable default share shortcut %d: %s", shareID, err)
			continue
		}
		if err := inventory.IsValidShare(share); err != nil {
			f.l.Warning("Skip invalid default share shortcut %d: %s", shareID, err)
			continue
		}
		if share.Edges.File == nil || share.Edges.User == nil {
			f.l.Warning("Skip incomplete default share shortcut %d", shareID)
			continue
		}

		name := share.Edges.File.Name
		fileType := types.FileType(share.Edges.File.Type)
		_, _, _, err = f.fileClient.CreateFile(ctx, root, &inventory.CreateFileParameters{
			FileType:   fileType,
			Name:       name,
			IsSymbolic: true,
			Metadata: map[string]string{
				MetadataSharedRedirect: fs.NewShareUri(hashid.EncodeShareID(f.hasher, share.ID), ""),
				MetadataSharedOwner:    hashid.EncodeUserID(f.hasher, share.Edges.User.ID),
			},
		})
		if err != nil {
			f.l.Warning("Failed to create default share shortcut %d: %s", shareID, err)
			continue
		}
	}
}

func (f *DBFS) getNavigator(ctx context.Context, path *fs.URI, requiredCapabilities ...NavigatorCapability) (Navigator, error) {
	pathFs := path.FileSystem()
	config := f.settingClient.DBFS(ctx)
	navigatorId := f.navigatorId(path)
	var (
		res Navigator
	)
	f.mu.Lock()
	defer f.mu.Unlock()
	if navigator, ok := f.navigators[navigatorId]; ok {
		res = navigator
	} else {
		var n Navigator
		switch pathFs {
		case constants.FileSystemMy:
			n = NewMyNavigator(f.user, f.fileClient, f.userClient, f.l, config, f.hasher)
		case constants.FileSystemShare:
			n = NewShareNavigatorWithACL(f.user, f.fileClient, f.shareClient, f.l, config, f.hasher, f.vasClient,
				f.shareACLClient, f.filePermissionClient)
		case constants.FileSystemTrash:
			n = NewTrashNavigator(f.user, f.fileClient, f.l, config, f.hasher)
		case constants.FileSystemSharedWithMe:
			n = NewSharedWithMeNavigator(f.user, f.fileClient, f.shareClient, f.shareACLClient,
				f.settingClient, f.l, config, f.hasher)
		default:
			return nil, fmt.Errorf("unknown file system %q", pathFs)
		}

		// retrieve state if context hint is provided
		if stateID, ok := ctx.Value(ContextHintCtxKey{}).(uuid.UUID); ok && stateID != uuid.Nil {
			cacheKey := NavigatorStateCachePrefix + stateID.String() + "_" + navigatorId
			if stateRaw, ok := f.stateKv.Get(cacheKey); ok {
				if err := n.RestoreState(stateRaw.(State)); err != nil {
					f.l.Warning("Failed to restore state for navigator %q: %s", navigatorId, err)
				} else {
					f.l.Info("Navigator %q restored state (%q) successfully", navigatorId, stateID)
				}
			} else {
				// State expire, refresh it
				n.PersistState(f.stateKv, cacheKey)
			}
		}

		f.navigators[navigatorId] = n
		res = n
	}

	if preparer, ok := res.(capabilityPreparer); ok && len(requiredCapabilities) > 0 {
		if err := preparer.PrepareCapabilities(ctx, path); err != nil {
			return nil, err
		}
	}

	if recorder, ok := res.(capabilityRecorder); ok {
		recorder.RecordRequiredCapabilities(requiredCapabilities)
	}

	// Check fs capabilities
	capabilities := res.Capabilities(false).Capability
	for _, capability := range requiredCapabilities {
		if !capabilities.Enabled(int(capability)) {
			return nil, fs.ErrNotSupportedAction.WithError(fmt.Errorf("action %v is not supported under current fs", capability))
		}
	}

	return res, nil
}

func (f *DBFS) navigatorId(path *fs.URI) string {
	uidHashed := hashid.EncodeUserID(f.hasher, f.user.ID)
	switch path.FileSystem() {
	case constants.FileSystemMy:
		return fmt.Sprintf("%s/%s/%d", constants.FileSystemMy, path.ID(uidHashed), f.user.ID)
	case constants.FileSystemShare:
		return fmt.Sprintf("%s/%s/%d", constants.FileSystemShare, path.ID(uidHashed), f.user.ID)
	case constants.FileSystemTrash:
		return fmt.Sprintf("%s/%s", constants.FileSystemTrash, path.ID(uidHashed))
	default:
		return fmt.Sprintf("%s/%s/%d", path.FileSystem(), path.ID(uidHashed), f.user.ID)
	}
}

// generateSavePath generates the physical save path for the upload request.
func generateSavePath(policy *ent.StoragePolicy, req *fs.UploadRequest, user *ent.User) string {
	currentTime := time.Now()
	dynamicReplace := func(rule string, pathAvailable bool) string {
		return util.ReplaceMagicVar(rule, fs.Separator, pathAvailable, false, currentTime, user.ID, req.Props.Uri.Name(), req.Props.Uri.Dir(), "")
	}

	dirRule := policy.DirNameRule
	dirRule = filepath.ToSlash(dirRule)
	dirRule = dynamicReplace(dirRule, true)

	nameRule := policy.FileNameRule
	nameRule = dynamicReplace(nameRule, false)

	return path.Join(path.Clean(dirRule), nameRule)
}

func canMoveOrCopyTo(src, dst *fs.URI, isCopy bool) bool {
	if isCopy {
		return src.FileSystem() == dst.FileSystem() && src.FileSystem() == constants.FileSystemMy
	} else {
		switch src.FileSystem() {
		case constants.FileSystemMy:
			return dst.FileSystem() == constants.FileSystemMy || dst.FileSystem() == constants.FileSystemTrash
		case constants.FileSystemTrash:
			return dst.FileSystem() == constants.FileSystemMy

		}
	}

	return false
}

func allAncestors(targets []*File) []*ent.File {
	return lo.Map(
		lo.UniqBy(
			lo.FlatMap(targets, func(value *File, index int) []*File {
				return value.Ancestors()
			}),
			func(item *File) int {
				return item.ID()
			},
		),
		func(item *File, index int) *ent.File {
			return item.Model
		},
	)
}

func WithBypassOwnerCheck(ctx context.Context) context.Context {
	return context.WithValue(ctx, ByPassOwnerCheckCtxKey{}, true)
}

// errorText renders err for inclusion in a wrapped error. Plain err.Error() is
// not enough: a few ent/driver errors produce an empty string, which leaves a
// message ending in a bare colon and tells the operator nothing.
func errorText(err error) string {
	if err == nil {
		return "<nil>"
	}
	if msg := err.Error(); msg != "" {
		return msg
	}
	return fmt.Sprintf("%T", err)
}
