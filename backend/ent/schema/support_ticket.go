package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"time"
)

type SupportTicket struct{ ent.Schema }

func (SupportTicket) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_tickets"}, entsql.Checks(map[string]string{
		"support_ticket_status_check":               "status IN ('pending','in_progress','waiting_user','resolved','closed')",
		"support_ticket_priority_check":             "priority IN ('low','normal','high','urgent')",
		"support_ticket_version_check":              "version>0",
		"support_ticket_public_version_check":       "public_version>0",
		"support_ticket_last_sequence_check":        "last_sequence>=0",
		"support_ticket_last_public_sequence_check": "last_public_sequence>=0 AND last_public_sequence<=last_sequence",
		"support_ticket_attachment_bytes_check":     "attachment_bytes>=0",
	})}
}
func (SupportTicket) Fields() []ent.Field {
	return []ent.Field{
		field.String("number").MaxLen(50).Unique(),
		field.Int64("user_id"),
		field.Int64("category_id"),
		field.String("category_name").MaxLen(200),
		field.String("subject").MaxLen(200),
		field.String("status").MaxLen(20),
		field.String("priority").MaxLen(16),
		field.Int64("assignee_id").Optional().Nillable(),
		field.JSON("reference_snapshot", []domain.TicketReference{}).Default([]domain.TicketReference{}).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "'[]'::jsonb", dialect.SQLite: "'[]'"})).SchemaType(map[string]string{dialect.Postgres: "jsonb"}),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("updated_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("public_updated_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("last_public_reply_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("waiting_since").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("first_response_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("first_resolved_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("resolved_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Time("closed_at").Optional().Nillable().SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
		field.Int64("version").Default(1),
		field.Int64("public_version").Default(1),
		field.Int64("last_sequence").Default(0),
		field.Int64("last_public_sequence").Default(0),
		field.Int64("attachment_bytes").Default(0),
	}
}
func (SupportTicket) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id", "created_at"),
		index.Fields("status", "updated_at"),
		index.Fields("assignee_id", "status"),
		index.Fields("category_id"),
		index.Fields("updated_at"),
		index.Fields("status", "resolved_at"),
	}
}

func (SupportTicket) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("category", SupportTicketCategory.Type).Ref("tickets").Field("category_id").Unique().Required(),
		edge.To("messages", SupportTicketMessage.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("events", SupportTicketEvent.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("reads", SupportTicketRead.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("requests", SupportTicketRequest.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("notification_jobs", SupportTicketNotificationJob.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
	}
}
