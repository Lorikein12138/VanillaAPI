package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SupportTicketReplyTemplate struct{ ent.Schema }

func (SupportTicketReplyTemplate) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_reply_templates"}}
}
func (SupportTicketReplyTemplate) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(200),
		field.String("body").SchemaType(map[string]string{dialect.Postgres: "text"}),
		field.Int64("category_id").Optional().Nillable(),
		field.Bool("enabled").Default(true),
		field.Int("sort_order").Default(0),
	}
}
func (SupportTicketReplyTemplate) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("category_id", "enabled", "sort_order"),
	}
}

func (SupportTicketReplyTemplate) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("category", SupportTicketCategory.Type).Ref("templates").Field("category_id").Unique(),
	}
}
