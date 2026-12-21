package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

type SupportTicketAttachment struct{ ent.Schema }

func (SupportTicketAttachment) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "support_ticket_attachments"}, entsql.Checks(map[string]string{
		"support_ticket_attachment_size_check":         "size>0",
		"support_ticket_attachment_content_size_check": "length(content)=size",
	})}
}
func (SupportTicketAttachment) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("message_id"),
		field.String("filename").MaxLen(255),
		field.String("mime_type").MaxLen(100),
		field.Int64("size"),
		field.String("digest").MaxLen(64),
		field.Bytes("content").Sensitive(),
	}
}
func (SupportTicketAttachment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("message_id"),
	}
}

func (SupportTicketAttachment) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("message", SupportTicketMessage.Type).Ref("attachments").Field("message_id").Unique().Required(),
	}
}
