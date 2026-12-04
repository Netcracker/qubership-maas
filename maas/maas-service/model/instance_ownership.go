package model

// InstanceOwnership records which KafkaInstance / RabbitInstance CR owns a broker instance row.
// Not part of the manager REST API: REST bodies can neither read nor set it.
// A non-empty CRNamespace means the row is CR-managed.
type InstanceOwnership struct {
	CRNamespace string `gorm:"column:cr_namespace" pg:"cr_namespace" json:"-"`
	CRName      string `gorm:"column:cr_name" pg:"cr_name" json:"-"`
}

// Managed is true when a CR owns this row (cr_namespace is set).
func (o InstanceOwnership) Managed() bool {
	return o.CRNamespace != ""
}
