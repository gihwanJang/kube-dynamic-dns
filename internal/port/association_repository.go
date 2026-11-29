package port

import (
	"context"

	"github.com/google/uuid"
)

// RecordTargetAssociation represents a link between a Record and a Target.
type RecordTargetAssociation struct {
	RecordID uuid.UUID
	TargetID uuid.UUID
}

// AssociationRepository manages the N:M links between Records and Targets.
type AssociationRepository interface {
	// Link links a record and a target. It is a no-op if they are already linked.
	Link(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error

	// Unlink removes the link between a record and a target.
	Unlink(ctx context.Context, recordID uuid.UUID, targetID uuid.UUID) error

	// ListTargetsByRecord returns the IDs of all targets linked to the record.
	ListTargetsByRecord(ctx context.Context, recordID uuid.UUID) ([]uuid.UUID, error)

	// ListRecordsByTarget returns the IDs of all records linked to the target.
	ListRecordsByTarget(ctx context.Context, targetID uuid.UUID) ([]uuid.UUID, error)

	// ReplaceTargets replaces all of the record's target links.
	// It deletes the existing links and relinks the record to the new list of target IDs.
	ReplaceTargets(ctx context.Context, recordID uuid.UUID, targetIDs []uuid.UUID) error
}
