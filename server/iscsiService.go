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

func (a *App) CreateIscsiService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.IscsiService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	iscsiServiceCreate, err := newCreateIscsiService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateIscsiService(ctx, iscsiServiceCreate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("iSCSI Service created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "iscsi_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) UpdateIscsiService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.IscsiService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	iscsiServiceUpdate, err := newUpdateIscsiService(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.UpdateIscsiService(ctx, parameters.SVM, iscsiServiceUpdate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("iSCSI Service updated successfully", info, WriteResult{
		Operation:    "update",
		ResourceType: "iscsi_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
		State:        boolPtrState(parameters.Enabled),
	})
}

func (a *App) DeleteIscsiService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.IscsiService) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := newDeleteIscsiService(parameters); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.DeleteIscsiService(ctx, parameters.SVM)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("iSCSI Service deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "iscsi_service",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
	})
}

func (a *App) ModifyIscsiService(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.IscsiServiceModify) (*mcp.CallToolResult, WriteResult, error) {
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
		iscsiServiceUpdate, err := newUpdateIscsiService(tool.IscsiService{SVM: parameters.SVM, Enabled: parameters.IscsiServiceUpdate.Enabled})
		if err != nil {
			return writeError(err)
		}

		err = client.UpdateIscsiService(ctx, parameters.SVM, iscsiServiceUpdate)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("iSCSI Service updated successfully", info, WriteResult{
			Operation:    "update",
			ResourceType: "iscsi_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
			State:        boolPtrState(parameters.IscsiServiceUpdate.Enabled),
		})
	case "delete":
		err = client.DeleteIscsiService(ctx, parameters.SVM)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("iSCSI Service deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "iscsi_service",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.SVM,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

func (a *App) CreateNetworkIPInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NetworkIPInterface) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	networkIPInterfaceCreate, err := newCreateNetworkIPInterface(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateNetworkIPInterface(ctx, networkIPInterfaceCreate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("Network IP interface created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "network_ip_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
		Scope:        parameters.Scope,
	})
}

func (a *App) UpdateNetworkIPInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NetworkIPInterface) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	networkIPInterfaceUpdate, err := newUpdateNetworkIPInterface(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.UpdateNetworkIPInterface(ctx, parameters.Scope, parameters.Name, parameters.SVM, networkIPInterfaceUpdate)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("Network IP interface updated successfully", info, WriteResult{
		Operation:    "update",
		ResourceType: "network_ip_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
		Scope:        parameters.Scope,
	})
}

func (a *App) DeleteNetworkIPInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NetworkIPInterface) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateNwInterface(parameters.Name, parameters.Scope, parameters.SVM); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}
	ctx, info := rest.WithWriteInfo(ctx)
	err = client.DeleteNetworkIPInterface(ctx, parameters.Scope, parameters.Name, parameters.SVM)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("Network IP interface deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "network_ip_interface",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.Name,
		Scope:        parameters.Scope,
	})
}

func (a *App) ModifyNetworkIPInterface(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.NetworkIPInterfaceModify) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	if err := validateNwInterface(parameters.Name, parameters.Scope, parameters.SVM); err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	switch parameters.Operation {
	case "update":
		networkIPInterfaceUpdate, err := newUpdateNetworkIPInterface(tool.NetworkIPInterface{
			Name:          parameters.Name,
			Scope:         parameters.Scope,
			SVM:           parameters.SVM,
			AutoRevert:    parameters.NetworkIPInterfaceUpdate.AutoRevert,
			ServicePolicy: parameters.NetworkIPInterfaceUpdate.ServicePolicy,
		})
		if err != nil {
			return writeError(err)
		}

		err = client.UpdateNetworkIPInterface(ctx, parameters.Scope, parameters.Name, parameters.SVM, networkIPInterfaceUpdate)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("Network IP interface updated successfully", info, WriteResult{
			Operation:    "update",
			ResourceType: "network_ip_interface",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.Name,
			Scope:        parameters.Scope,
		})
	case "delete":
		err = client.DeleteNetworkIPInterface(ctx, parameters.Scope, parameters.Name, parameters.SVM)
		if err != nil {
			return writeError(err)
		}

		return writeSuccess("Network IP interface deleted successfully", info, WriteResult{
			Operation:    "delete",
			ResourceType: "network_ip_interface",
			Cluster:      parameters.Cluster,
			SVM:          parameters.SVM,
			Name:         parameters.Name,
			Scope:        parameters.Scope,
		})
	default:
		return writeError(fmt.Errorf("unsupported operation %q; supported values: update, delete", parameters.Operation))
	}
}

func newCreateIscsiService(in tool.IscsiService) (ontap.IscsiService, error) {
	out := ontap.IscsiService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.TargetAlias != "" {
		out.Target.Alias = in.TargetAlias
	}

	out.SVM = ontap.NameAndUUID{Name: in.SVM}
	if in.Enabled != nil {
		out.Enabled = strconv.FormatBool(*in.Enabled)
	}
	return out, nil
}

func newUpdateIscsiService(in tool.IscsiService) (ontap.IscsiService, error) {
	out := ontap.IscsiService{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if in.Enabled == nil {
		return out, errors.New("at least one field must be provided for update (e.g. enabled)")
	}
	out.Enabled = strconv.FormatBool(*in.Enabled)
	return out, nil
}

func newDeleteIscsiService(in tool.IscsiService) error {
	if in.SVM == "" {
		return errors.New("SVM name is required")
	}
	return nil
}

func newCreateNetworkIPInterface(in tool.NetworkIPInterface) (ontap.NetworkIPInterface, error) {
	out := ontap.NetworkIPInterface{}
	if in.Name == "" {
		return out, errors.New("network interface name is required")
	}
	out.Name = in.Name

	if in.Scope != "" {
		out.Scope = in.Scope
	}

	if in.IPAddress == "" && in.IPNetmask == "" && in.Subnet == "" {
		return out, errors.New("network IP address and IP netmask OR network subnet is required")
	}

	if in.Subnet != "" {
		out.Subnet.Name = in.Subnet
	} else {
		if in.IPAddress == "" || in.IPNetmask == "" {
			return out, errors.New("network IP address and IP netmask are required")
		}
		out.IP = ontap.IP{Address: in.IPAddress, Netmask: in.IPNetmask}
	}

	if in.HomeNode == "" && in.BroadcastDomain == "" {
		return out, errors.New("home node name OR broadcast domain is required")
	}
	if in.HomeNode != "" {
		out.Location.HomeNode.Name = in.HomeNode
	}
	if in.BroadcastDomain != "" {
		out.Location.BroadcastDomain.Name = in.BroadcastDomain
	}

	if in.SVM == "" && in.IPSpace == "" {
		return out, errors.New("SVM name OR IPSpace name is required")
	}

	if in.SVM != "" {
		out.SVM = ontap.NameAndUUID{Name: in.SVM}
	}
	if in.IPSpace != "" {
		out.IPSpace = ontap.NameAndUUID{Name: in.IPSpace}
	}
	if in.ServicePolicy != "" {
		out.ServicePolicy.Name = in.ServicePolicy
	}

	return out, nil
}

func newUpdateNetworkIPInterface(in tool.NetworkIPInterface) (ontap.NetworkIPInterface, error) {
	out := ontap.NetworkIPInterface{}

	if err := validateNwInterface(in.Name, in.Scope, in.SVM); err != nil {
		return out, err
	}

	hasUpdates := false
	if in.AutoRevert != nil {
		out.Location.AutoRevert = strconv.FormatBool(*in.AutoRevert)
		hasUpdates = true
	}
	if in.ServicePolicy != "" {
		out.ServicePolicy.Name = in.ServicePolicy
		hasUpdates = true
	}
	if !hasUpdates {
		return out, errors.New("at least one supported update field must be provided; only auto_revert and service_policy are supported for update")
	}

	return out, nil
}

func validateNwInterface(name, scope, svm string) error {
	if name == "" {
		return errors.New("network interface name is required")
	}
	if scope == "" {
		return errors.New("scope is required")
	}
	if scope == "svm" && svm == "" {
		return errors.New("SVM name is required")
	}
	return nil
}
