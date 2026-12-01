package setting

import (
	"github.com/cloudreve/Cloudreve/v4/application/constants"
	"github.com/cloudreve/Cloudreve/v4/application/dependency"
	"github.com/cloudreve/Cloudreve/v4/ent"
	"github.com/cloudreve/Cloudreve/v4/inventory"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/boolset"
	"github.com/cloudreve/Cloudreve/v4/pkg/filemanager/fs"
	"github.com/cloudreve/Cloudreve/v4/pkg/hashid"
	"github.com/cloudreve/Cloudreve/v4/pkg/serializer"
	"github.com/cloudreve/Cloudreve/v4/pkg/util"
	"github.com/cloudreve/Cloudreve/v4/service/audit"
	"github.com/gin-gonic/gin"
)

// WebDAVAccountService WebDAV 账号管理服务
type WebDAVAccountService struct {
	ID uint `uri:"id" binding:"required,min=1"`
}

// WebDAVAccountCreateService WebDAV 账号创建服务
type WebDAVAccountCreateService struct {
	Path string `json:"path" binding:"required,min=1,max=65535"`
	Name string `json:"name" binding:"required,min=1,max=255"`
}

// WebDAVAccountUpdateReadonlyService WebDAV 修改只读性服务
type WebDAVAccountUpdateReadonlyService struct {
	ID       uint `json:"id" binding:"required,min=1"`
	Readonly bool `json:"readonly"`
}

// WebDAVMountCreateService WebDAV 挂载创建服务
type WebDAVMountCreateService struct {
	Path   string `json:"path" binding:"required,min=1,max=65535"`
	Policy string `json:"policy" binding:"required,min=1"`
}

//// Unmount 取消目录挂载
//func (service *WebDAVListService) Unmount(c *gin.Context, user *model.User) serializer.Response {
//	folderID, _ := c.Get("object_id")
//	folder, err := model.GetFoldersByIDs([]uint{folderID.(uint)}, user.ID)
//	if err != nil || len(folder) == 0 {
//		return serializer.ErrDeprecated(serializer.CodeParentNotExist, "", err)
//	}
//
//	if err := folder[0].Mount(0); err != nil {
//		return serializer.DBErrDeprecated("Failed to update folder record", err)
//	}
//
//	return serializer.Response{}
//}

type (
	ListDavAccountsService struct {
		PageSize      int    `form:"page_size" binding:"required,min=10,max=100"`
		NextPageToken string `form:"next_page_token"`
		// Protocol 过滤协议入口（webdav / ftp）；空值向后兼容视为 webdav。
		Protocol string `form:"protocol"`
	}
	ListDavAccountParamCtx struct{}
)

// Accounts 列出DAV账号（按协议过滤）
func (service *ListDavAccountsService) List(c *gin.Context) (*ListDavAccountResponse, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	hasher := dep.HashIDEncoder()
	davAccountClient := dep.DavAccountClient()

	protocol, err := types.ParseDavAccountProtocol(service.Protocol)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid protocol", err)
	}

	args := &inventory.ListDavAccountArgs{
		UserID:   user.ID,
		Protocol: protocol,
		PaginationArgs: &inventory.PaginationArgs{
			UseCursorPagination: true,
			PageSize:            service.PageSize,
			PageToken:           service.NextPageToken,
		},
	}

	res, err := davAccountClient.List(c, args)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to list dav accounts", err)
	}

	return BuildListDavAccountResponse(res, hasher), nil
}

type (
	CreateDavAccountService struct {
		Uri             string `json:"uri" binding:"required"`
		Name            string `json:"name" binding:"required,min=1,max=255"`
		Readonly        bool   `json:"readonly"`
		Proxy           bool   `json:"proxy"`
		DisableSysFiles bool   `json:"disable_sys_files"`
		// Protocol 协议入口（webdav / ftp）；空值向后兼容视为 webdav。
		// Update 不接受修改 protocol。
		Protocol string `json:"protocol"`
	}
	CreateDavAccountParamCtx struct{}
)

// Create 创建DAV账号（WebDAV / FTP 共用，按 protocol 区分）
func (service *CreateDavAccountService) Create(c *gin.Context) (*DavAccount, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)

	protocol, err := types.ParseDavAccountProtocol(service.Protocol)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid protocol", err)
	}

	bs, err := service.validateAndGetBs(user, protocol)
	if err != nil {
		return nil, err
	}

	davAccountClient := dep.DavAccountClient()
	account, err := davAccountClient.Create(c, &inventory.CreateDavAccountParams{
		UserID:   user.ID,
		Name:     service.Name,
		URI:      service.Uri,
		Password: util.RandString(32, util.RandomLowerCases),
		Protocol: protocol,
		Options:  bs,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to create dav account", err)
	}

	audit.Record(c, auditEventForProtocol(protocol, audit.EventWebdavAccountCreate, audit.EventFtpAccountCreate), &audit.LogEntry{
		AccountID:  account.ID,
		Account:    account.Name,
		AccountURI: account.URI,
	}, audit.WithUser(user.ID))

	accountRes := BuildDavAccount(account, dep.HashIDEncoder())
	return &accountRes, nil
}

// Update updates an existing account
func (service *CreateDavAccountService) Update(c *gin.Context) (*DavAccount, error) {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	accountId := hashid.FromContext(c)

	// Find existing account
	davAccountClient := dep.DavAccountClient()
	account, err := davAccountClient.GetByIDAndUserID(c, accountId, user.ID)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeNotFound, "Account not exist", err)
	}

	// Update 不改 protocol：以存量账户的协议校验权限位
	protocol, err := types.ParseDavAccountProtocol(account.Protocol)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeInternalSetting, "Invalid account protocol", err)
	}

	bs, err := service.validateAndGetBs(user, protocol)
	if err != nil {
		return nil, err
	}

	// Update account
	account, err = davAccountClient.Update(c, accountId, &inventory.CreateDavAccountParams{
		Name:    service.Name,
		URI:     service.Uri,
		Options: bs,
	})
	if err != nil {
		return nil, serializer.NewError(serializer.CodeDBError, "Failed to update dav account", err)
	}

	audit.Record(c, auditEventForProtocol(protocol, audit.EventWebdavAccountUpdate, audit.EventFtpAccountUpdate), &audit.LogEntry{
		AccountID:  account.ID,
		Account:    account.Name,
		AccountURI: account.URI,
	}, audit.WithUser(user.ID))

	accountRes := BuildDavAccount(account, dep.HashIDEncoder())
	return &accountRes, nil
}

// auditEventForProtocol picks the audit event matching the account protocol,
// so FTP account CRUD is not mislabeled as WebDAV (docs/ftp-plan.md §8 item 23).
func auditEventForProtocol(protocol types.DavAccountProtocol, webdavEvent, ftpEvent audit.EventType) audit.EventType {
	if protocol == types.DavAccountProtocolFTP {
		return ftpEvent
	}
	return webdavEvent
}

func (service *CreateDavAccountService) validateAndGetBs(user *ent.User, protocol types.DavAccountProtocol) (*boolset.BooleanSet, error) {
	// 组总开关按协议分支：只开 FTP 不开 WebDAV 的组也能创建 FTP 账户
	groupPermission := types.GroupPermissionWebDAV
	proxyPermission := types.GroupPermissionWebDAVProxy
	if protocol == types.DavAccountProtocolFTP {
		groupPermission = types.GroupPermissionFtp
		proxyPermission = types.GroupPermissionFtpProxy
	}

	if !user.Edges.Group.Permissions.Enabled(int(groupPermission)) {
		return nil, serializer.NewError(serializer.CodeGroupNotAllowed, "protocol is not enabled for this user group", nil)
	}

	uri, err := fs.NewUriFromString(service.Uri)
	if err != nil {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid URI", err)
	}

	// Only "my" and "share" fs is allowed in DAV accounts (both protocols)
	if uriFs := uri.FileSystem(); uri.SearchParameters() != nil ||
		(uriFs != constants.FileSystemMy && uriFs != constants.FileSystemShare) {
		return nil, serializer.NewError(serializer.CodeParamErr, "Invalid URI", nil)
	}

	bs := boolset.BooleanSet{}
	if service.Readonly {
		boolset.Set(types.DavAccountReadOnly, true, &bs)
	}

	if service.DisableSysFiles {
		boolset.Set(types.DavAccountDisableSysFiles, true, &bs)
	}

	if service.Proxy && user.Edges.Group.Permissions.Enabled(int(proxyPermission)) {
		boolset.Set(types.DavAccountProxy, true, &bs)
	}
	return &bs, nil
}

func DeleteDavAccount(c *gin.Context) error {
	dep := dependency.FromContext(c)
	user := inventory.UserFromContext(c)
	accountId := hashid.FromContext(c)

	// Find existing account
	davAccountClient := dep.DavAccountClient()
	account, err := davAccountClient.GetByIDAndUserID(c, accountId, user.ID)
	if err != nil {
		return serializer.NewError(serializer.CodeNotFound, "Account not exist", err)
	}

	if err := davAccountClient.Delete(c, accountId); err != nil {
		return serializer.NewError(serializer.CodeDBError, "Failed to delete dav account", err)
	}

	protocol, perr := types.ParseDavAccountProtocol(account.Protocol)
	if perr != nil {
		protocol = types.DavAccountProtocolWebDAV
	}
	audit.Record(c, auditEventForProtocol(protocol, audit.EventWebdavAccountDelete, audit.EventFtpAccountDelete), &audit.LogEntry{
		AccountID:  account.ID,
		Account:    account.Name,
		AccountURI: account.URI,
	}, audit.WithUser(user.ID))

	return nil
}
