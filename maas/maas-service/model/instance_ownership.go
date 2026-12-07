package model

// InstanceOwnership records which KafkaInstance / RabbitInstance CR owns a broker instance row.
// Not part of the manager REST API: REST bodies can neither read nor set it.
// A non-empty CRNamespace means the row is CR-managed.
type InstanceOwnership struct {
	CRNamespace string `gorm:"column:cr_namespace" pg:"cr_namespace" json:"-"`
	// CRName is a safety check for the one-CR-per-namespace rule. During a rename (create new,
	// delete old) a second CR briefly exists: it backs off with DuplicateNamespace instead of taking
	// the row, and the old CR's finalizer does not release a row that another CR owns.
	CRName string `gorm:"column:cr_name" pg:"cr_name" json:"-"`
}

// Managed is true when a CR owns this row (cr_namespace is set).
func (o InstanceOwnership) Managed() bool {
	return o.CRNamespace != ""
}
