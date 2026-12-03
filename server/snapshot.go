package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/ontap"
	"github.com/netapp/ontap-mcp/rest"
	"github.com/netapp/ontap-mcp/tool"
)

func (a *App) CreateSnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.Snapshot) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	snapshotCreate, err := newCreateSnapshot(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.CreateSnapshot(ctx, snapshotCreate, parameters.Volume, parameters.SVM); err != nil {
		return writeError(err)
	}

	return writeSuccess("Snapshot created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "snapshot",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Volume:       parameters.Volume,
		Name:         parameters.Name,
	})
}

func (a *App) DeleteSnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.Snapshot) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if parameters.SVM == "" {
		return writeError(errors.New("SVM name is required"))
	}
	if parameters.Volume == "" {
		return writeError(errors.New("volume name is required"))
	}
	if parameters.Name == "" {
		return writeError(errors.New("snapshot name is required"))
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.DeleteSnapshot(ctx, parameters.Volume, parameters.SVM, parameters.Name); err != nil {
		return writeError(err)
	}

	return writeSuccess("Snapshot deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "snapshot",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Volume:       parameters.Volume,
		Name:         parameters.Name,
	})
}

func (a *App) RestoreSnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.Snapshot) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	snapshotRestore, err := newRestoreSnapshot(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.RestoreSnapshot(ctx, parameters.Volume, parameters.SVM, snapshotRestore); err != nil {
		return writeError(err)
	}

	return writeSuccess("Snapshot restored successfully", info, WriteResult{
		Operation:    "restore",
		ResourceType: "snapshot",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Volume:       parameters.Volume,
		Name:         parameters.Name,
	})
}

func (a *App) ModifySnapshot(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapshotModify) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if parameters.SVM == "" {
		return writeError(errors.New("SVM name is required"))
	}
	if parameters.Volume == "" {
		return writeError(errors.New("volume name is required"))
	}
	if parameters.Name == "" {
		return writeError(errors.New("snapshot name is required"))
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	snapshot := tool.Snapshot{
		Cluster: parameters.Cluster,
		SVM:     parameters.SVM,
		Volume:  parameters.Volume,
		Name:    parameters.Name,
	}

	ctx, info := rest.WithWriteInfo(ctx)
	switch parameters.Operation {
	case "restore":
		snapshotRestore, err := newRestoreSnapshot(snapshot)
		if err != nil {
			return writeError(err)
		}

		if err := client.RestoreSnapshot(ctx, parameters.Volume, parameters.SVM, snapshotRestore); err != nil {
			return writeError(err)
		}

		return writeSuccess("Snapshot restored successfully", info, WriteResult{
			Operation:    "restore",
			ResourceType: "snapshot",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Volume:       parameters.Volume,
			Name:         parameters.Name,
		})
	case "delete":
		if err := client.DeleteSnapshot(ctx, parameters.Volume, parameters.SVM, parameters.Name); err != nil {
			return writeError(err)
		}

		return writeSuccess("Snapshot deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "snapshot",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Volume:       parameters.Volume,
			Name:         parameters.Name,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: restore, delete", parameters.Operation))
	}
}

func newCreateSnapshot(in tool.Snapshot) (ontap.Snapshot, error) {
	out := ontap.Snapshot{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Volume == "" {
		return out, errors.New("volume name is required")
	}
	if in.Name == "" {
		return out, errors.New("snapshot name is required")
	}

	out.Name = in.Name
	return out, nil
}

func newRestoreSnapshot(in tool.Snapshot) (ontap.SnapshotRestore, error) {
	out := ontap.SnapshotRestore{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Volume == "" {
		return out, errors.New("volume name is required")
	}
	if in.Name == "" {
		return out, errors.New("snapshot name is required")
	}

	out.RestoreTo.Snapshot.Name = in.Name
	return out, nil
}
