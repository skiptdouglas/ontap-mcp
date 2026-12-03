package server

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/ontap"
	"github.com/netapp/ontap-mcp/rest"
	"github.com/netapp/ontap-mcp/tool"
)

func (a *App) CreateFCPService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCPService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	fcpServiceCreate, err := newCreateFCPService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateFCPService(ctx, fcpServiceCreate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FCP service created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "fcp_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) UpdateFCPService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCPService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	fcpServiceUpdate, err := newUpdateFCPService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.UpdateFCPService(ctx, parameters.SVM, fcpServiceUpdate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FCP service updated successfully", info, WriteResult{
		Operation:    "update",
		ResourceType: "fcp_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) DeleteFCPService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCPService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := newDeleteFCPService(parameters); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.DeleteFCPService(ctx, parameters.SVM)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FCP service deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "fcp_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
	})
}

func (a *App) ModifyFCPService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCPServiceModify) (*mcp.CallToolResult, WriteResult, error) {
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
		fcpServiceUpdate, err := newUpdateFCPService(tool.FCPService{SVM: parameters.SVM, Enabled: parameters.FCPServiceUpdate.Enabled})
		if err != nil {
			return writeError(err)
		}

		err = client.UpdateFCPService(ctx, parameters.SVM, fcpServiceUpdate)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("FCP service updated successfully", info, WriteResult{
			Operation:    "update",
			ResourceType: "fcp_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
			State:        boolPtrState(parameters.FCPServiceUpdate.Enabled),
		})
	case "delete":
		err = client.DeleteFCPService(ctx, parameters.SVM)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("FCP service deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "fcp_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

func newCreateFCPService(in tool.FCPService) (ontap.FCPService, error) {
	out := ontap.FCPService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}

	out.SVM = ontap.NameAndUUID{Name: in.SVM}
	if in.Enabled != nil {
		out.Enabled = strconv.FormatBool(*in.Enabled)
	}
	return out, nil
}

func newUpdateFCPService(in tool.FCPService) (ontap.FCPService, error) {
	out := ontap.FCPService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Enabled == nil {
		return out, errors.New("at least one field must be provided for update (e.g. enabled)")
	}
	out.Enabled = strconv.FormatBool(*in.Enabled)
	return out, nil
}

func newDeleteFCPService(in tool.FCPService) error {
	if in.SVM == "" {
		return errors.New("SVM name is required")
	}
	return nil
}

func (a *App) CreateFCInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCInterfaceCreate) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	fcInterfaceCreate, err := newCreateFCInterface(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateFCInterface(ctx, fcInterfaceCreate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FC interface created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "fc_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) UpdateFCInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCInterface) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	fcInterfaceUpdate, err := newUpdateFCInterface(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.UpdateFCInterface(ctx, parameters.SVM, parameters.Name, fcInterfaceUpdate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FC interface updated successfully", info, WriteResult{
		Operation:    "update",
		ResourceType: "fc_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) DeleteFCInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCInterface) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := newDeleteFCInterface(parameters); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.DeleteFCInterface(ctx, parameters.SVM, parameters.Name)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("FC interface deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "fc_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
	})
}

func (a *App) ModifyFCInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.FCInterfaceModify) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if parameters.SVM == "" {
		return writeError(errors.New("SVM name is required"))
	}
	if parameters.Name == "" {
		return writeError(errors.New("FC interface name is required"))
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	switch parameters.Operation {
	case "update":
		fcInterfaceUpdate, err := newUpdateFCInterface(tool.FCInterface{
			SVM:          parameters.SVM,
			Name:         parameters.Name,
			Enabled:      parameters.FCInterfaceUpdate.Enabled,
			HomeNodeName: parameters.FCInterfaceUpdate.HomeNodeName,
			HomePortName: parameters.FCInterfaceUpdate.HomePortName,
		})
		if err != nil {
			return writeError(err)
		}

		err = client.UpdateFCInterface(ctx, parameters.SVM, parameters.Name, fcInterfaceUpdate)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("FC interface updated successfully", info, WriteResult{
			Operation:    "update",
			ResourceType: "fc_interface",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.Name,
			State:        boolPtrState(parameters.FCInterfaceUpdate.Enabled),
		})
	case "delete":
		err = client.DeleteFCInterface(ctx, parameters.SVM, parameters.Name)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("FC interface deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "fc_interface",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.Name,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

func newCreateFCInterface(in tool.FCInterfaceCreate) (ontap.FCInterface, error) {
	out := ontap.FCInterface{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Name == "" {
		return out, errors.New("FC interface name is required")
	}
	if in.DataProtocol == "" {
		return out, errors.New("data protocol is required")
	}
	if in.HomeNodeName == "" {
		return out, errors.New("home node name is required")
	}
	if in.HomePortName == "" {
		return out, errors.New("home port name is required")
	}

	out.SVM = ontap.NameAndUUID{Name: in.SVM}
	out.Name = in.Name
	out.DataProtocol = in.DataProtocol
	out.Location = ontap.FCInterfaceLocation{
		HomePort: ontap.FCInterfacePort{
			Name: in.HomePortName,
			Node: ontap.NameAndUUID{Name: in.HomeNodeName},
		},
	}
	if in.Enabled != nil {
		out.Enabled = strconv.FormatBool(*in.Enabled)
	}
	return out, nil
}

func newUpdateFCInterface(in tool.FCInterface) (ontap.FCInterface, error) {
	out := ontap.FCInterface{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Name == "" {
		return out, errors.New("FC interface name is required")
	}

	hasUpdates := false
	if in.Enabled != nil {
		out.Enabled = strconv.FormatBool(*in.Enabled)
		hasUpdates = true
	}
	if (in.HomeNodeName == "" && in.HomePortName != "") || (in.HomeNodeName != "" && in.HomePortName == "") {
		return out, errors.New("both location.home_port.node.name and location.home_port.name must be provided together or both omitted")
	}
	if in.HomeNodeName != "" && in.HomePortName != "" {
		out.Location = ontap.FCInterfaceLocation{
			HomePort: ontap.FCInterfacePort{
				Name: in.HomePortName,
				Node: ontap.NameAndUUID{Name: in.HomeNodeName},
			},
		}
		hasUpdates = true
	}
	if !hasUpdates {
		return out, errors.New("at least one supported update field must be provided; only enabled and home-node & home-port are supported for update")
	}
	return out, nil
}

func newDeleteFCInterface(in tool.FCInterface) error {
	if in.SVM == "" {
		return errors.New("SVM name is required")
	}
	if in.Name == "" {
		return errors.New("FC interface name is required")
	}
	return nil
}
