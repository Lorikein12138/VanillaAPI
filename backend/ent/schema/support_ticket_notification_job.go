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

type SupportTicketNotificationJob struct{ ent.Schema }

func (SupportTicketNotificationJob) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_notification_jobs"}, entsql.Checks(map[string]string{
		"support_ticket_notification_purpose_check":  "recipient_purpose IN ('owner','assignee')",
		"support_ticket_notification_status_check":   "status IN ('pending','leased','done','failed')",
		"support_ticket_notification_attempts_check": "attempts>=0",
	})}
}
func (SupportTicketNotificationJob) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("ticket_id"),
		field.Int64("event_id"),
		field.Int64("recipient_id"),
		field.String("notification_type").MaxLen(32),
		field.String("recipient_purpose").MaxLen(16),
		field.String("status").MaxLen(16).Default("pending"),
		field.Int("attempts").Default(0),
		field.Time("next_attempt_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.String("lease_token").MaxLen(100).Default(""),
		field.Time("lease_until").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (SupportTicketNotificationJob) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("event_id", "recipient_id", "notification_type").Unique(),
		index.Fields("status", "next_attempt_at"),
	}
}

func (SupportTicketNotificationJob) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("ticket", SupportTicket.Type).Ref("notification_jobs").Field("ticket_id").Unique().Required(),
		edge.From("event", SupportTicketEvent.Type).Ref("notification_jobs").Field("event_id").Unique().Required(),
	}
}
