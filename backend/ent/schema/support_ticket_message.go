package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"time"
)

type SupportTicketMessage struct{ ent.Schema }

func (SupportTicketMessage) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_messages"}, entsql.Checks(map[string]string{
		"support_ticket_message_sequence_check":          "sequence>0",
		"support_ticket_message_public_sequence_check":   "public_sequence>0 AND public_sequence<=sequence",
		"support_ticket_message_role_check":              "author_role IN ('user','admin','system')",
		"support_ticket_message_visibility_check":        "visibility IN ('public','internal')",
		"support_ticket_message_public_visibility_check": "((visibility='public')=(public_sequence IS NOT NULL))",
	})}
}
func (SupportTicketMessage) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("ticket_id"),
		field.Int64("sequence"),
		field.Int64("public_sequence").Optional().Nillable(),
		field.Int64("author_id"),
		field.String("author_role").MaxLen(16),
		field.String("author_name").MaxLen(255),
		field.String("actor_scope").MaxLen(200),
		field.String("visibility").MaxLen(16),
		field.String("body").Sensitive().SchemaType(map[string]string{dialect.Postgres: "text"}),
		field.Time("edited_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (SupportTicketMessage) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("ticket_id", "sequence").Unique(),
		index.Fields("ticket_id", "public_sequence").Unique(),
		index.Fields("ticket_id", "visibility", "sequence"),
	}
}

func (SupportTicketMessage) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("ticket", SupportTicket.Type).Ref("messages").Field("ticket_id").Unique().Required(),
		edge.To("attachments", SupportTicketAttachment.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
	}
}
