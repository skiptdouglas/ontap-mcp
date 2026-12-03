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

func (a *App) CreateDNS(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.DNSServiceCreate) (*mcp.CallToolResult, WriteResult, error) {
	if !a.locks.TryLock(parameters.Cluster) {
		return writeError(fmt.Errorf("another write operation is in progress on cluster %s, please try again", parameters.Cluster))
	}
	defer a.locks.Unlock(parameters.Cluster)

	dns, err := newCreateDNS(parameters)
	if err != nil {
		return writeError(err)
	}

	client, err := a.getClient(parameters.Cluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = client.CreateDNS(ctx, dns)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("DNS configuration created successfully", info, WriteResult{
		Operation:    "create",
		ResourceType: "dns",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
	})
}

func (a *App) DeleteDNS(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.DNSServiceDelete) (*mcp.CallToolResult, WriteResult, error) {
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
	err = client.DeleteDNS(ctx, parameters.SVM)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("DNS configuration deleted successfully", info, WriteResult{
		Operation:    "delete",
		ResourceType: "dns",
		Cluster:      parameters.Cluster,
		SVM:          parameters.SVM,
		Name:         parameters.SVM,
	})
}

func newCreateDNS(in tool.DNSServiceCreate) (ontap.DNSConfig, error) {
	out := ontap.DNSConfig{}
	if in.SVM == "" {
		return out, errors.New("SVM name is required")
	}
	if len(in.Domains) == 0 {
		return out, errors.New("at least one DNS domain is required")
	}
	if len(in.Servers) == 0 {
		return out, errors.New("at least one DNS server is required")
	}

	out.SVM = ontap.NameAndUUID{Name: in.SVM}
	out.Domains = in.Domains
	out.Servers = in.Servers
	out.SkipConfigValidation = in.SkipConfigValidation
	return out, nil
}
