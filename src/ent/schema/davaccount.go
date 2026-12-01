package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/cloudreve/Cloudreve/v4/inventory/types"
	"github.com/cloudreve/Cloudreve/v4/pkg/boolset"
)

// DavAccount holds the schema definition for the DavAccount entity.
type DavAccount struct {
	ent.Schema
}

// Fields of the DavAccount.
func (DavAccount) Fields() []ent.Field {
	return []ent.Field{
		field.String("name"),
		field.Text("uri"),
		field.String("password").
			Sensitive(),
		// protocol 区分账户的协议入口（webdav / ftp）。存量记录经自动
		// 迁移默认为 webdav，见 docs/ftp-plan.md §1。
		field.String("protocol").
			Default(string(types.DavAccountProtocolWebDAV)),
		field.Bytes("options").GoType(&boolset.BooleanSet{}),
		field.JSON("props", &types.DavAccountProps{}).
			Optional(),
		field.Int("owner_id"),
	}
}

// Edges of the DavAccount.
func (DavAccount) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("owner", User.Type).
			Ref("dav_accounts").
			Field("owner_id").
			Unique().
			Required(),
	}
}

// Indexes of the DavAccount.
func (DavAccount) Indexes() []ent.Index {
	return []ent.Index{
		// 密码由服务端随机生成（RandString(32)），同 (owner, password) 组合
		// 跨协议复用的概率可忽略；加入 protocol 为防御性放宽，允许 WebDAV
		// 与 FTP 账户行共存（docs/ftp-plan.md §8 第 7/26 项）。
		index.Fields("owner_id", "password", "protocol").
			Unique(),
	}
}

func (DavAccount) Mixin() []ent.Mixin {
	return []ent.Mixin{
		CommonMixin{},
	}
}
