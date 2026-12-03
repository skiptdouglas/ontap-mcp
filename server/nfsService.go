package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/ontap"
	"github.com/netapp/ontap-mcp/rest"
	"github.com/netapp/ontap-mcp/tool"
)

func (a *App) CreateNFSService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NFSService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	nfsService, err := newCreateNFSService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateNFSService(ctx, nfsService)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("NFS service created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "nfs_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(nfsService.Enabled),
	})
}

func (a *App) UpdateNFSService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NFSService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	nfsService, err := newUpdateNFSService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = client.UpdateNFSService(ctx, parameters.SVM, nfsService)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("NFS service updated successfully", info, WriteResult{
		Operation:    "update",
		ResourceType: "nfs_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) DeleteNFSService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NFSService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if parameters.SVM == "" {
		return writeError(errors.New("SVM name is required"))
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = client.DeleteNFSService(ctx, parameters.SVM)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("NFS service deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "nfs_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
	})
}

func (a *App) ModifyNFSService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NFSServiceModify) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if parameters.SVM == "" {
		return writeError(errors.New("SVM name is required"))
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	switch parameters.Operation {
	case "update":
		nfsService, err := updateNFSServiceValidation(parameters.NFSServiceUpdate)
		if err != nil {
			return writeError(err)
		}

		err = client.UpdateNFSService(ctx, parameters.SVM, nfsService)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("NFS service updated successfully", info, WriteResult{
			Operation:    "update",
			ResourceType: "nfs_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
			State:        boolPtrState(parameters.NFSServiceUpdate.Enabled),
		})
	case "delete":
		err = client.DeleteNFSService(ctx, parameters.SVM)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("NFS service deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "nfs_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

const nfsServiceUpdateRequired = "at least one updatable field must be provided: enabled, v3_enabled, v40_enabled, v41_enabled, v41_pnfs_enabled, v41_trunking_enabled, rdma_enabled, v42_enabled, or v4_id_domain"

type nfsServiceFields struct {
	enabled    *bool
	v3         *bool
	v40        *bool
	v41        *bool
	pnfs       *bool
	trunking   *bool
	rdma       *bool
	v42        *bool
	v4IDDomain string
}

func nfsFieldsFromService(in tool.NFSService) nfsServiceFields {
	return nfsServiceFields{
		enabled:    in.Enabled,
		v3:         in.V3Enabled,
		v40:        in.V40Enabled,
		v41:        in.V41Enabled,
		pnfs:       in.V41PNFSEnabled,
		trunking:   in.V41TrunkingEnabled,
		rdma:       in.RDMAEnabled,
		v42:        in.V42Enabled,
		v4IDDomain: in.V4IDDomain,
	}
}

func nfsFieldsFromUpdate(in tool.NFSServiceUpdate) nfsServiceFields {
	return nfsServiceFields{
		enabled:    in.Enabled,
		v3:         in.V3Enabled,
		v40:        in.V40Enabled,
		v41:        in.V41Enabled,
		pnfs:       in.V41PNFSEnabled,
		trunking:   in.V41TrunkingEnabled,
		rdma:       in.RDMAEnabled,
		v42:        in.V42Enabled,
		v4IDDomain: in.V4IDDomain,
	}
}

func applyNFSServiceFields(out *ontap.NFSService, in nfsServiceFields) (bool, error) {
	hasUpdate := false
	take := func(value *bool) *bool {
		if value == nil {
			return nil
		}
		v := *value
		hasUpdate = true
		return &v
	}

	out.Enabled = take(in.enabled)
	out.Protocol.V3Enabled = take(in.v3)
	out.Protocol.V40Enabled = take(in.v40)
	v41 := take(in.v41)
	out.Protocol.V41Enabled = v41
	pnfs := take(in.pnfs)
	out.Protocol.V41Features.PNFSEnabled = pnfs
	trunking := take(in.trunking)
	out.Protocol.V41Features.TrunkingEnabled = trunking
	out.Transport.RDMAEnabled = take(in.rdma)
	out.Protocol.V42Enabled = take(in.v42)

	if d := strings.TrimSpace(in.v4IDDomain); d != "" {
		out.Protocol.V4IDDomain = d
		hasUpdate = true
	}

	if v41 != nil && !*v41 {
		if pnfs != nil && *pnfs {
			return false, errors.New("v41_pnfs_enabled cannot be true when v41_enabled is false")
		}
		if trunking != nil && *trunking {
			return false, errors.New("v41_trunking_enabled cannot be true when v41_enabled is false")
		}
	}

	return hasUpdate, nil
}

func updateNFSServiceValidation(in tool.NFSServiceUpdate) (ontap.NFSService, error) {
	out := ontap.NFSService{}
	hasUpdate, err := applyNFSServiceFields(&out, nfsFieldsFromUpdate(in))
	if err != nil {
		return out, err
	}
	if !hasUpdate {
		return out, errors.New(nfsServiceUpdateRequired)
	}
	return out, nil
}

func newCreateNFSService(in tool.NFSService) (ontap.NFSService, error) {
	out := ontap.NFSService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	out.SVM = ontap.NameAndUUID{Name: in.SVM}

	if _, err := applyNFSServiceFields(&out, nfsFieldsFromService(in)); err != nil {
		return out, err
	}
	if out.Enabled == nil {
		enabled := true
		out.Enabled = &enabled
	}
	return out, nil
}

func newUpdateNFSService(in tool.NFSService) (ontap.NFSService, error) {
	out := ontap.NFSService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}

	hasUpdate, err := applyNFSServiceFields(&out, nfsFieldsFromService(in))
	if err != nil {
		return out, err
	}
	if !hasUpdate {
		return out, errors.New(nfsServiceUpdateRequired)
	}
	return out, nil
}
