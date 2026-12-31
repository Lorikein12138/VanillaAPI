package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// RedeemCodeUsage holds the schema definition for the RedeemCodeUsage entity.
//
// 自定义余额兑换码使用记录：记录每个用户使用自定义余额兑换码的情况
type RedeemCodeUsage struct {
	ent.Schema
}

func (RedeemCodeUsage) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entsql.Annotation{Table: "redeem_code_usages"},
	}
}

func (RedeemCodeUsage) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("redeem_code_id").
			Comment("自定义余额兑换码ID"),
		field.Int64("user_id").
			Comment("使用用户ID"),
		field.Float("value").
			SchemaType(map[string]string{dialect.Postgres: "decimal(20,8)"}).
			Comment("实际赠送金额"),
		field.Time("used_at").
			Default(time.Now).
			SchemaType(map[string]string{dialect.Postgres: "timestamptz"}).
			Comment("使用时间"),
	}
}

func (RedeemCodeUsage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("redeem_code", RedeemCode.Type).
			Ref("usages").
			Field("redeem_code_id").
			Required().
			Unique(),
		edge.From("user", User.Type).
			Ref("redeem_code_usages").
			Field("user_id").
			Required().
			Unique(),
	}
}

func (RedeemCodeUsage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("redeem_code_id", "used_at", "id"),
		index.Fields("user_id", "used_at"),
		// 每个用户每个自定义余额兑换码只能使用一次
		index.Fields("redeem_code_id", "user_id").Unique(),
	}
}
