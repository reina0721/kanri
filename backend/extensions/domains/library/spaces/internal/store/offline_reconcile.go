package store

import (
	"context"
	"errors"
	"strings"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/library/spaces/api"
)

const (
	recoveryVaultFolderName = "Offline Recovery Vault"
	maxOfflineReconcileOps  = 200
)

func validateClientNodeID(raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", true
	}
	if len(id) < 8 || len(id) > 64 {
		return "", false
	}
	for _, r := range id {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' || r == '_') {
			return "", false
		}
	}
	return id, true
}

func (s *Store) findExistingClientNode(ctx context.Context, spaceID, clientNodeID string, actor api.Actor) (api.Node, bool, error) {
	if clientNodeID == "" {
		return api.Node{}, false, nil
	}
	st, err := s.store()
	if err != nil {
		return api.Node{}, false, err
	}
	var existing nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", spaceID),
			datastore.Eq("nodeId", clientNodeID),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		&existing,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil || !found {
		return api.Node{}, false, err
	}
	if _, capErr := s.requireVisibleAndCap(ctx, spaceID, existing.NodeID, existing.AncestorIDs, actor, capBrowse); capErr != nil {
		// Anti-enumeration guard: never reveal node existence or parentId to unauthorized callers.
		return api.Node{}, false, nil
	}
	dec, _ := s.evalNode(ctx, spaceID, existing.NodeID, existing.AncestorIDs, actor)
	return toNode(existing, dec), true, nil
}

func (s *Store) ensureOfflineRecoveryVault(ctx context.Context, actor api.Actor, now int64) (string, string, error) {
	personal, err := s.GetOrCreatePersonalSpace(ctx, actor, now)
	if err != nil {
		return "", "", err
	}
	st, err := s.store()
	if err != nil {
		return "", "", err
	}
	var folder nodeDoc
	found, err := st.Collection(colNodes).FindOne(
		ctx,
		datastore.And(
			datastore.Eq("spaceId", personal.SpaceID),
			datastore.Eq("parentId", ""),
			datastore.Eq("normalizedName", strings.ToLower(recoveryVaultFolderName)),
			datastore.Eq("active", true),
			datastore.Exists("deletedAt", false),
		),
		&folder,
		datastore.WithOnePrimaryRead(),
	)
	if err != nil {
		return "", "", err
	}
	if found {
		return personal.SpaceID, folder.NodeID, nil
	}
	created, err := s.CreateFolder(ctx, api.CreateFolderInput{
		SpaceID: personal.SpaceID,
		Name:    recoveryVaultFolderName,
		Actor:   actor,
		Now:     now,
	})
	if err != nil {
		return "", "", err
	}
	return personal.SpaceID, created.NodeID, nil
}

// ReconcileOfflineMutations replays Local-First UUIDv7 node creations in topological order.
// When the target parent was deleted or permissions were revoked while offline, it automatically
// rescues the node (and its children) into the user's personal Offline Recovery Vault with zero data loss.
func (s *Store) ReconcileOfflineMutations(ctx context.Context, in api.OfflineReconcileInput) (api.OfflineReconcileResult, error) {
	if !in.Actor.ScopeAllowed("files:write") {
		return api.OfflineReconcileResult{}, api.ErrForbidden
	}
	if len(in.Mutations) > maxOfflineReconcileOps {
		return api.OfflineReconcileResult{}, api.ErrInvalidInput
	}
	res := api.OfflineReconcileResult{
		SpaceID:  in.SpaceID,
		Outcomes: make([]api.OfflineMutationOutcome, 0, len(in.Mutations)),
	}
	// Track clientNodeIDs rescued during this batch so their children also land under them in the vault.
	rescuedNodes := map[string]struct{}{}
	var vaultSpaceID, vaultFolderID string
	ensureVault := func() (string, string, error) {
		if vaultSpaceID != "" && vaultFolderID != "" {
			return vaultSpaceID, vaultFolderID, nil
		}
		spID, fldID, err := s.ensureOfflineRecoveryVault(ctx, in.Actor, in.Now)
		if err != nil {
			return "", "", err
		}
		vaultSpaceID, vaultFolderID = spID, fldID
		return spID, fldID, nil
	}

	for _, op := range in.Mutations {
		cid, ok := validateClientNodeID(op.ClientNodeID)
		if !ok || cid == "" {
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: op.ClientNodeID,
				Status:       "rejected",
				Reason:       "invalid_client_node_id",
				SpaceID:      in.SpaceID,
			})
			continue
		}
		if existing, found, fErr := s.findExistingClientNode(ctx, in.SpaceID, cid, in.Actor); fErr == nil && found {
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: cid,
				Status:       "already_exists",
				SpaceID:      in.SpaceID,
				NodeID:       existing.NodeID,
				ParentID:     existing.ParentID,
			})
			continue
		}

		// If parent was already rescued in this same topological batch, place child directly under it in the vault.
		if _, parentRescued := rescuedNodes[strings.TrimSpace(op.ParentID)]; parentRescued {
			vSpace, vFolder, vErr := ensureVault()
			if vErr != nil {
				res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
					ClientNodeID: cid,
					Status:       "rejected",
					Reason:       "recovery_vault_unavailable",
					SpaceID:      in.SpaceID,
				})
				continue
			}
			rescued, rErr := s.createOfflineNode(ctx, vSpace, strings.TrimSpace(op.ParentID), cid, op, in.Actor, in.Now)
			if rErr != nil {
				rescued, rErr = s.createOfflineNode(ctx, vSpace, vFolder, cid, op, in.Actor, in.Now)
			}
			if rErr != nil {
				res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
					ClientNodeID: cid,
					Status:       "rejected",
					Reason:       rErr.Error(),
					SpaceID:      in.SpaceID,
				})
				continue
			}
			rescuedNodes[cid] = struct{}{}
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID:    cid,
				Status:          "rescued_to_recovery_vault",
				Reason:          "parent_rescued",
				SpaceID:         in.SpaceID,
				NodeID:          rescued.NodeID,
				ParentID:        rescued.ParentID,
				RescuedSpaceID:  vSpace,
				RescuedParentID: rescued.ParentID,
			})
			continue
		}

		created, err := s.createOfflineNode(ctx, in.SpaceID, strings.TrimSpace(op.ParentID), cid, op, in.Actor, in.Now)
		if err == nil {
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: cid,
				Status:       "reconciled",
				SpaceID:      in.SpaceID,
				NodeID:       created.NodeID,
				ParentID:     created.ParentID,
			})
			continue
		}

		var reason string
		switch {
		case errors.Is(err, api.ErrNotFound), errors.Is(err, api.ErrNotAFolder):
			reason = "parent_deleted"
		case errors.Is(err, api.ErrForbidden), errors.Is(err, api.ErrApprovalRequired):
			reason = "permission_revoked"
		default:
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: cid,
				Status:       "rejected",
				Reason:       err.Error(),
				SpaceID:      in.SpaceID,
			})
			continue
		}

		vSpace, vFolder, vErr := ensureVault()
		if vErr != nil {
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: cid,
				Status:       "rejected",
				Reason:       reason,
				SpaceID:      in.SpaceID,
			})
			continue
		}
		rescued, rErr := s.createOfflineNode(ctx, vSpace, vFolder, cid, op, in.Actor, in.Now)
		if rErr != nil {
			// Handle duplicate name or global nodeId_unique collision in recovery vault with zero data loss.
			opCopy := op
			opCopy.Name = op.Name + " (" + cid[:min(8, len(cid))] + ")"
			rescued, rErr = s.createOfflineNode(ctx, vSpace, vFolder, "", opCopy, in.Actor, in.Now)
		}
		if rErr != nil {
			res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
				ClientNodeID: cid,
				Status:       "rejected",
				Reason:       rErr.Error(),
				SpaceID:      in.SpaceID,
			})
			continue
		}
		rescuedNodes[cid] = struct{}{}
		res.Outcomes = append(res.Outcomes, api.OfflineMutationOutcome{
			ClientNodeID:    cid,
			Status:          "rescued_to_recovery_vault",
			Reason:          reason,
			SpaceID:         in.SpaceID,
			NodeID:          rescued.NodeID,
			ParentID:        rescued.ParentID,
			RescuedSpaceID:  vSpace,
			RescuedParentID: vFolder,
		})
	}
	return res, nil
}

func (s *Store) createOfflineNode(ctx context.Context, spaceID, parentID, clientNodeID string, op api.OfflineMutationOp, actor api.Actor, now int64) (api.Node, error) {
	if strings.EqualFold(strings.TrimSpace(op.Kind), api.NodeKindFolder) {
		return s.CreateFolder(ctx, api.CreateFolderInput{
			SpaceID:      spaceID,
			ParentID:     parentID,
			ClientNodeID: clientNodeID,
			Name:         op.Name,
			Actor:        actor,
			Now:          now,
		})
	}
	inlineText := op.InlineText
	if inlineText == nil && strings.TrimSpace(op.BlobHash) == "" {
		empty := ""
		inlineText = &empty
	}
	return s.CreateFile(ctx, api.CreateFileInput{
		SpaceID:      spaceID,
		ParentID:     parentID,
		ClientNodeID: clientNodeID,
		Name:         op.Name,
		InlineText:   inlineText,
		BlobHash:     op.BlobHash,
		MIMEType:     op.MIMEType,
		Actor:        actor,
		Now:          now,
	})
}
