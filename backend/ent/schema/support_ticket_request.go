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

type SupportTicketRequest struct{ ent.Schema }

func (SupportTicketRequest) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_requests"}}
}
func (SupportTicketRequest) Fields() []ent.Field {
	return []ent.Field{
		field.String("actor_scope").MaxLen(200),
		field.String("operation").MaxLen(40),
		field.String("request_id").MaxLen(128),
		field.String("fingerprint").MaxLen(64),
		field.Int64("ticket_id"),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (SupportTicketRequest) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("actor_scope", "operation", "request_id").Unique(),
	}
}

func (SupportTicketRequest) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("ticket", SupportTicket.Type).Ref("requests").Field("ticket_id").Unique().Required(),
	}
}
