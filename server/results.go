package server

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/rest"
)

// ListClustersResponse is the structured output returned by list_registered_clusters.
type ListClustersResponse struct {
	Clusters   []clusterInfo `json:"clusters"`
	NumRecords int           `json:"num_records"`
}

// WriteResult is the structured output returned by write tools alongside
// their human-readable text message.
type WriteResult struct {
	Operation          string   `json:"operation" jsonschema:"operation performed (e.g. create, update, delete, restore, add, remove, initialize, break, resync, abort, transfer)"`
	ResourceType       string   `json:"resource_type" jsonschema:"ONTAP resource type affected"`
	Cluster            string   `json:"cluster_name,omitempty" jsonschema:"cluster name"`
	UUID               string   `json:"uuid,omitempty" jsonschema:"resource UUID if known or returned by ONTAP"`
	Name               string   `json:"name,omitempty" jsonschema:"resource name"`
	NewName            string   `json:"new_name,omitempty" jsonschema:"new resource name when renamed"`
	JobUUID            string   `json:"job_uuid,omitempty" jsonschema:"ONTAP async job UUID if the operation ran as a job"`
	State              string   `json:"state,omitempty" jsonschema:"resulting resource or operation state"`
	SVM                string   `json:"svm_name,omitempty" jsonschema:"owning SVM name"`
	Volume             string   `json:"volume_name,omitempty" jsonschema:"owning volume name"`
	PolicyName         string   `json:"policy_name,omitempty" jsonschema:"policy name"`
	ScheduleName       string   `json:"schedule_name,omitempty" jsonschema:"schedule name"`
	LUNName            string   `json:"lun_name,omitempty" jsonschema:"LUN name or path"`
	IGroupName         string   `json:"igroup_name,omitempty" jsonschema:"initiator group name"`
	Initiators         []string `json:"initiators,omitempty" jsonschema:"initiator names"`
	SubsystemName      string   `json:"subsystem_name,omitempty" jsonschema:"NVMe subsystem name"`
	NamespaceName      string   `json:"namespace_name,omitempty" jsonschema:"NVMe namespace name"`
	HostNQNs           []string `json:"host_nqns,omitempty" jsonschema:"NVMe host NQNs"`
	Scope              string   `json:"scope,omitempty" jsonschema:"network interface scope"`
	SourcePath         string   `json:"source_path,omitempty" jsonschema:"SnapMirror source path"`
	DestinationPath    string   `json:"destination_path,omitempty" jsonschema:"SnapMirror destination path"`
	SourceCluster      string   `json:"source_cluster_name,omitempty" jsonschema:"source cluster name for peering operations"`
	SourceSVM          string   `json:"source_svm_name,omitempty" jsonschema:"source SVM name for peering operations"`
	DestinationCluster string   `json:"destination_cluster_name,omitempty" jsonschema:"destination cluster name for peering operations"`
	DestinationSVM     string   `json:"destination_svm_name,omitempty" jsonschema:"destination SVM name for peering operations"`
	Message            string   `json:"message" jsonschema:"human-readable summary of the completed operation"`
}

func writeSuccess(msg string, info *rest.WriteInfo, r WriteResult) (*mcp.CallToolResult, WriteResult, error) {
	r.Message = msg
	if info != nil {
		uuid, jobUUID, state := info.Snapshot()
		if r.UUID == "" && uuid != "" {
			r.UUID = uuid
		}
		if r.JobUUID == "" && jobUUID != "" {
			r.JobUUID = jobUUID
		}
		if r.State == "" && state != "" {
			r.State = state
		}
	}
	if r.State == "" {
		r.State = defaultWriteState(r.Operation)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: msg},
		},
	}, r, nil
}

func defaultWriteState(op string) string {
	switch op {
	case "delete", "remove":
		return "deleted"
	case "restore":
		return "restored"
	case "break":
		return "broken_off"
	case "resync":
		return "snapmirrored"
	case "abort":
		return "aborted"
	default:
		return "success"
	}
}

func writeError(err error) (*mcp.CallToolResult, WriteResult, error) {
	return errorResult(err), WriteResult{}, err
}

func boolPtrState(b *bool) string {
	if b == nil {
		return ""
	}
	if *b {
		return "enabled"
	}
	return "disabled"
}
