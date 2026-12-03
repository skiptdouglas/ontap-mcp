package server

import (
	"context"
	"errors"
	"fmt"
	"github.com/netapp/ontap-mcp/rest"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/ontap"
	"github.com/netapp/ontap-mcp/tool"
)

func (a *App) CreateSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirrorCreate) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	rel, err := newCreateSnapMirror(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.CreateSnapMirror(ctx, rel); err != nil {
		return writeError(err)
	}

	return writeSuccess("SnapMirror relationship created successfully", info, WriteResult{
		Operation:       "create",
		ResourceType:    "snapmirror",
		Cluster:         parameters.Cluster,
		SourcePath:      parameters.SourcePath,
		DestinationPath: parameters.DestinationPath,
		PolicyName:      parameters.PolicyName,
	})
}

func (a *App) UpdateSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	rel, err := newUpdateSnapMirror(parameters)
	if err != nil {
		return writeError(err)
	}
	return a.updateSnapMirror(ctx, client, parameters.Cluster, "update", parameters.DestinationPath, rel, "SnapMirror relationship updated successfully")
}

func (a *App) DeleteSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.DeleteSnapMirror(ctx, parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	return writeSuccess("SnapMirror relationship deleted successfully", info, WriteResult{
		Operation:       "delete",
		ResourceType:    "snapmirror",
		Cluster:         parameters.Cluster,
		DestinationPath: parameters.DestinationPath,
	})
}

func (a *App) ModifySnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirrorModify) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	switch parameters.Operation {
	case "update":
		switch parameters.SnapMirrorUpdate.SnapMirrorOperation {
		case "initialize":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                "snapmirrored",
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, "initialize", parameters.DestinationPath, rel, "SnapMirror relationship initialized successfully")
		case "break":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                "broken_off",
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, "break", parameters.DestinationPath, rel, "SnapMirror relationship broken successfully")
		case "resync":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                "snapmirrored",
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, "resync", parameters.DestinationPath, rel, "SnapMirror relationship resynced successfully")
		case "pause", "quiesce":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                "paused",
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, parameters.SnapMirrorUpdate.SnapMirrorOperation, parameters.DestinationPath, rel, "SnapMirror relationship paused successfully")
		case "resume":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                "snapmirrored",
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, "resume", parameters.DestinationPath, rel, "SnapMirror relationship resumed successfully")
		case "":
			rel, err := newUpdateSnapMirror(tool.SnapMirror{
				DestinationPath:      parameters.DestinationPath,
				PolicyName:           parameters.SnapMirrorUpdate.PolicyName,
				TransferScheduleName: parameters.SnapMirrorUpdate.TransferScheduleName,
				State:                parameters.SnapMirrorUpdate.State,
			})
			if err != nil {
				return writeError(err)
			}
			return a.updateSnapMirror(ctx, client, parameters.Cluster, "update", parameters.DestinationPath, rel, "SnapMirror relationship updated successfully")
		default:
			return writeError(fmt.Errorf("unsupported snapmirror_operation %q; supported values: initialize, break, resync, pause, quiesce, resume", parameters.SnapMirrorUpdate.SnapMirrorOperation))
		}
	case "delete":
		ctx, info := rest.WithWriteInfo(ctx)
		err = client.DeleteSnapMirror(ctx, parameters.DestinationPath)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("SnapMirror relationship deleted successfully", info, WriteResult{
			Operation:       "delete",
			ResourceType:    "snapmirror",
			Cluster:         parameters.Cluster,
			DestinationPath: parameters.DestinationPath,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

func (a *App) InitializeSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	rel := ontap.SnapMirrorRelationship{State: "snapmirrored"}
	return a.updateSnapMirror(ctx, client, parameters.Cluster, "initialize", parameters.DestinationPath, rel, "SnapMirror relationship initialized successfully")
}

func (a *App) UpdateSnapMirrorTransfer(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.UpdateSnapMirrorTransfer(ctx, parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	return writeSuccess("SnapMirror transfer updated successfully", info, WriteResult{
		Operation:       "transfer",
		ResourceType:    "snapmirror_transfer",
		Cluster:         parameters.Cluster,
		DestinationPath: parameters.DestinationPath,
	})
}

func (a *App) AbortSnapMirrorTransfer(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	rel := ontap.SnapMirrorTransfer{State: "aborted"}
	if err := client.AbortSnapMirrorTransfer(ctx, parameters.DestinationPath, rel); err != nil {
		return writeError(err)
	}

	return writeSuccess("SnapMirror transfer aborted successfully", info, WriteResult{
		Operation:       "abort",
		ResourceType:    "snapmirror_transfer",
		Cluster:         parameters.Cluster,
		DestinationPath: parameters.DestinationPath,
		State:           "aborted",
	})
}

func (a *App) BreakSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	rel := ontap.SnapMirrorRelationship{State: "broken_off"}
	return a.updateSnapMirror(ctx, client, parameters.Cluster, "break", parameters.DestinationPath, rel, "SnapMirror relationship broken successfully")
}

func (a *App) ResyncSnapMirror(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.SnapMirror) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	if err := validateDestination(parameters.DestinationPath); err != nil {
		return writeError(err)
	}

	rel := ontap.SnapMirrorRelationship{State: "snapmirrored"}
	return a.updateSnapMirror(ctx, client, parameters.Cluster, "resync", parameters.DestinationPath, rel, "SnapMirror relationship resynced successfully")
}

func newCreateSnapMirror(in tool.SnapMirrorCreate) (ontap.SnapMirrorRelationship, error) {
	if in.SourcePath == "" {
		return ontap.SnapMirrorRelationship{}, errors.New("source.path is required")
	}
	if in.DestinationPath == "" {
		return ontap.SnapMirrorRelationship{}, errors.New("destination.path is required")
	}
	if in.PolicyName == "" {
		return ontap.SnapMirrorRelationship{}, errors.New("policy_name is required")
	}

	return ontap.SnapMirrorRelationship{
		Source:      ontap.SnapMirrorEndpoint{Path: in.SourcePath},
		Destination: ontap.SnapMirrorEndpoint{Path: in.DestinationPath},
		Policy:      ontap.NameAndUUID{Name: in.PolicyName},
	}, nil
}

func newUpdateSnapMirror(in tool.SnapMirror) (ontap.SnapMirrorRelationship, error) {
	out := ontap.SnapMirrorRelationship{}
	if err := validateDestination(in.DestinationPath); err != nil {
		return out, err
	}

	hasUpdate := false
	if in.PolicyName != "" {
		out.Policy = ontap.NameAndUUID{Name: in.PolicyName}
		hasUpdate = true
	}
	if in.TransferScheduleName != "" {
		out.TransferSchedule = ontap.NameAndUUID{Name: in.TransferScheduleName}
		hasUpdate = true
	}
	if in.State != "" {
		out.State = in.State
		hasUpdate = true
	}
	if !hasUpdate {
		return out, errors.New("at least one updatable field must be provided: policy_name, transfer_schedule.name or state")
	}
	return out, nil
}

func validateDestination(destPath string) error {
	if destPath == "" {
		return errors.New("destination.path is required")
	}
	return nil
}

func (a *App) updateSnapMirror(ctx context.Context, client *rest.Client, cluster, operation, destPath string, rel ontap.SnapMirrorRelationship, returnText string) (*mcp.CallToolResult, WriteResult, error) { //nolint:unparam
	uuid, rType, err := client.GetSnapMirrorUUIDAndType(ctx, destPath)
	if err != nil {
		return writeError(err)
	}

	if rel.State == "snapmirrored" && rType == "sync" {
		rel.State = "in_sync"
	}

	ctx, info := rest.WithWriteInfo(ctx)
	if err := client.UpdateSnapMirror(ctx, uuid, rel); err != nil {
		return writeError(err)
	}

	return writeSuccess(returnText, info, WriteResult{
		Operation:       operation,
		ResourceType:    "snapmirror",
		Cluster:         cluster,
		UUID:            uuid,
		DestinationPath: destPath,
		PolicyName:      rel.Policy.Name,
		State:           rel.State,
	})
}
