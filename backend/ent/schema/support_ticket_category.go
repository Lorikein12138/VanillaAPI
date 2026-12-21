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

type SupportTicketCategory struct{ ent.Schema }

func (SupportTicketCategory) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_categories"}, entsql.Checks(map[string]string{
		"support_ticket_category_priority_check": "default_priority IN ('low','normal','high','urgent')",
	})}
}
func (SupportTicketCategory) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").MaxLen(200),
		field.String("description").SchemaType(map[string]string{dialect.Postgres: "text"}).Default(""),
		field.Bool("enabled").Default(true),
		field.Int("sort_order").Default(0),
		field.String("default_priority").MaxLen(16).Default("normal"),
		field.Int64("default_assignee_id").Optional().Nillable(),
		field.String("seed_key").Optional().Nillable().MaxLen(50).Unique(),
	}
}
func (SupportTicketCategory) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("enabled", "sort_order"),
	}
}

func (SupportTicketCategory) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("tickets", SupportTicket.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("templates", SupportTicketReplyTemplate.Type).Annotations(entsql.OnDelete(entsql.NoAction)),
	}
}
