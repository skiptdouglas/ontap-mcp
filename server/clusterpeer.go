package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/rest"
	"github.com/netapp/ontap-mcp/tool"
)

var errSameCluster = errors.New("source and destination clusters must differ")

func (a *App) CreateClusterPeer(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.ClusterPeer) (*mcp.CallToolResult, WriteResult, error) {
	// Without this, the second TryLock below fails on the same cluster and reports a retryable lock conflict.
	if parameters.SourceCluster == parameters.DestinationCluster {
		return writeError(errSameCluster)
	}
	if !a.locks.TryLock(parameters.SourceCluster) {
		return writeError(fmt.Errorf("another write operation is in progress on source cluster %s, please try again", parameters.SourceCluster))
	}
	defer a.locks.Unlock(parameters.SourceCluster)
	if !a.locks.TryLock(parameters.DestinationCluster) {
		return writeError(fmt.Errorf("another write operation is in progress on destination cluster %s, please try again", parameters.DestinationCluster))
	}
	defer a.locks.Unlock(parameters.DestinationCluster)

	sourceClient, err := a.getClient(parameters.SourceCluster)
	if err != nil {
		return writeError(err)
	}

	destinationClient, err := a.getClient(parameters.DestinationCluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = sourceClient.CreateClusterPeer(ctx, destinationClient, parameters.SourceCluster, parameters.DestinationCluster)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("cluster peer relationship created successfully", info, WriteResult{
		Operation:          "create",
		ResourceType:       "cluster_peer",
		SourceCluster:      parameters.SourceCluster,
		DestinationCluster: parameters.DestinationCluster,
	})
}

func (a *App) DeleteClusterPeer(ctx context.Context, _ *mcp.CallToolRequest, parameters tool.ClusterPeer) (*mcp.CallToolResult, WriteResult, error) {
	// Without this, the second TryLock below fails on the same cluster and reports a retryable lock conflict.
	if parameters.SourceCluster == parameters.DestinationCluster {
		return writeError(errSameCluster)
	}
	if !a.locks.TryLock(parameters.SourceCluster) {
		return writeError(fmt.Errorf("another write operation is in progress on source cluster %s, please try again", parameters.SourceCluster))
	}
	defer a.locks.Unlock(parameters.SourceCluster)
	if !a.locks.TryLock(parameters.DestinationCluster) {
		return writeError(fmt.Errorf("another write operation is in progress on destination cluster %s, please try again", parameters.DestinationCluster))
	}
	defer a.locks.Unlock(parameters.DestinationCluster)

	sourceClient, err := a.getClient(parameters.SourceCluster)
	if err != nil {
		return writeError(err)
	}

	destinationClient, err := a.getClient(parameters.DestinationCluster)
	if err != nil {
		return writeError(err)
	}

	ctx, info := rest.WithWriteInfo(ctx)
	err = sourceClient.DeleteClusterPeer(ctx, destinationClient)
	if err != nil {
		return writeError(err)
	}

	return writeSuccess("cluster peer relationship deleted successfully", info, WriteResult{
		Operation:          "delete",
		ResourceType:       "cluster_peer",
		SourceCluster:      parameters.SourceCluster,
		DestinationCluster: parameters.DestinationCluster,
	})
}
