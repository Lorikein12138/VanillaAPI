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

type SupportTicketRead struct{ ent.Schema }

func (SupportTicketRead) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_reads"}, entsql.Checks(map[string]string{
		"support_ticket_read_sequence_check": "sequence>0",
	})}
}
func (SupportTicketRead) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("ticket_id"),
		field.String("actor_scope").MaxLen(200),
		field.Int64("sequence"),
		field.Time("updated_at").Default(time.Now).Annotations(entsql.DefaultExprs(map[string]string{dialect.Postgres: "now()", dialect.SQLite: "CURRENT_TIMESTAMP"})).SchemaType(map[string]string{dialect.Postgres: "timestamptz"}),
	}
}
func (SupportTicketRead) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("ticket_id", "actor_scope").Unique(),
	}
}

func (SupportTicketRead) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("ticket", SupportTicket.Type).Ref("reads").Field("ticket_id").Unique().Required(),
	}
}
