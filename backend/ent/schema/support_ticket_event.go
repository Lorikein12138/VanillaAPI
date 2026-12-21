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

type SupportTicketEvent struct{ ent.Schema }

func (SupportTicketEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_events"}}
}
func (SupportTicketEvent) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("ticket_id"),
		field.Int64("actor_id"),
		field.String("actor_scope").MaxLen(200),
		field.String("actor_name").MaxLen(255),
		field.String("key_id").MaxLen(128).Default(""),
		field.String("key_name").MaxLen(255).Default(""),
		field.String("event_type").MaxLen(32),
		field.String("label").Sensitive().SchemaType(map[string]string{dialect.Postgres: "text"}),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (SupportTicketEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("ticket_id", "created_at"),
		index.Fields("event_type", "created_at"),
	}
}

func (SupportTicketEvent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("ticket", SupportTicket.Type).Ref("events").Field("ticket_id").Unique().Required(),
		edge.To("notification_jobs", SupportTicketNotificationJob.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
	}
}
