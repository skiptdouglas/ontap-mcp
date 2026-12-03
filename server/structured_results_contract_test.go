package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/assert"
)

func callToolFull(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, map[string]any, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if res.StructuredContent == nil {
		return text, nil, res.IsError
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal StructuredContent for %s: %v", name, err)
	}
	var sc map[string]any
	if err := json.Unmarshal(raw, &sc); err != nil {
		t.Fatalf("unmarshal StructuredContent for %s: %v", name, err)
	}
	return text, sc, res.IsError
}

func TestListRegisteredClustersStructuredOutput(t *testing.T) {
	clusterResp := func(ver string, major int, san, disagg bool) exchange {
		return exchange{
			method: http.MethodGet,
			path:   "/api/cluster?fields=*",
			resp:   `{"version":{"full":"` + ver + `","generation":9,"major":` + itoa(major) + `,"minor":1},"san_optimized":` + boolJSON(san) + `,"disaggregated":` + boolJSON(disagg) + `}`,
		}
	}

	cs := newOrderedClusterSession(t, "multiplex", []string{"prod-b", "prod-a"}, map[string][]exchange{
		"prod-b": {clusterResp("NetApp Release 9.16.1", 16, false, false)},
		"prod-a": {clusterResp("NetApp Release 9.17.1", 17, true, true)},
	})

	text, sc, isErr := callToolFull(t, cs, "list_registered_clusters", map[string]any{})
	assert.False(t, isErr)
	assert.NotNil(t, sc)

	// Text content stays backward-compatible JSON array of clusterInfo.
	var textClusters []clusterInfo
	assert.Nil(t, json.Unmarshal([]byte(text), &textClusters))
	assert.Equal(t, len(textClusters), 2)
	assert.Equal(t, textClusters[0].Name, "prod-a")
	assert.Equal(t, textClusters[1].Name, "prod-b")

	// Structured output wraps clusters + num_records.
	assert.Equal[any](t, sc["num_records"], float64(2))
	clusters, ok := sc["clusters"].([]any)
	assert.True(t, ok)
	assert.Equal(t, len(clusters), 2)

	first := clusters[0].(map[string]any)
	assert.Equal(t, first["name"], "prod-a")
	assert.Equal(t, first["ontap_version"], "9.17")
	assert.Equal(t, first["model"], "asar2")

	second := clusters[1].(map[string]any)
	assert.Equal(t, second["name"], "prod-b")
	assert.Equal(t, second["ontap_version"], "9.16")
	assert.Equal(t, second["model"], "cdot")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func boolJSON(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func TestWriteToolsStructuredOutput(t *testing.T) {
	t.Run("create_volume captures async job_uuid and state", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodGet, path: "/api/cluster?fields=*", resp: `{"name":"contract-cluster","uuid":"c1","version":{"generation":9,"major":16,"minor":1}}`},
			{method: http.MethodPost, path: "/api/storage/volumes", status: http.StatusAccepted,
				body: `{"svm":{"name":"vs1"},"name":"app_vol","aggregates":[{"name":"aggr1"}],"size":1073741824}`,
				resp: `{"job":{"uuid":"job-vol-create-1"}}`},
			{method: http.MethodGet, path: "/api/cluster/jobs/job-vol-create-1",
				resp: `{"uuid":"job-vol-create-1","state":"success"}`},
		})

		text, sc, isErr := callToolFull(t, cs, "create_volume", map[string]any{
			"cluster_name":   contractCluster,
			"svm_name":       "vs1",
			"volume_name":    "app_vol",
			"aggregate_name": "aggr1",
			"size":           "1GB",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "Volume created successfully")
		assert.NotNil(t, sc)
		assert.Equal(t, sc["operation"], "create")
		assert.Equal(t, sc["resource_type"], "volume")
		assert.Equal(t, sc["cluster_name"], contractCluster)
		assert.Equal(t, sc["svm_name"], "vs1")
		assert.Equal(t, sc["name"], "app_vol")
		assert.Equal(t, sc["job_uuid"], "job-vol-create-1")
		assert.Equal(t, sc["state"], "success")
		assert.Equal[any](t, sc["message"], text)
	})

	t.Run("modify_volume update captures resource uuid, job_uuid, new_name, and state", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodGet, path: "/api/storage/volumes?fields=uuid&name=app_vol&svm.name=vs1",
				resp: `{"num_records":1,"records":[{"uuid":"vol-uuid-1"}]}`},
			{method: http.MethodPatch, path: "/api/storage/volumes/vol-uuid-1", status: http.StatusAccepted,
				body: `{"name":"app_vol_v2","state":"offline"}`,
				resp: `{"job":{"uuid":"job-vol-upd-1"}}`},
			{method: http.MethodGet, path: "/api/cluster/jobs/job-vol-upd-1",
				resp: `{"uuid":"job-vol-upd-1","state":"success"}`},
		})

		text, sc, isErr := callToolFull(t, cs, "modify_volume", map[string]any{
			"cluster_name": contractCluster,
			"operation":    "update",
			"svm_name":     "vs1",
			"volume_name":  "app_vol",
			"volume_update": map[string]any{
				"new_volume_name": "app_vol_v2",
				"state":           "offline",
			},
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "Volume updated successfully")
		assert.NotNil(t, sc)
		assert.Equal(t, sc["operation"], "update")
		assert.Equal(t, sc["resource_type"], "volume")
		assert.Equal(t, sc["uuid"], "vol-uuid-1")
		assert.Equal(t, sc["job_uuid"], "job-vol-upd-1")
		assert.Equal(t, sc["name"], "app_vol")
		assert.Equal(t, sc["new_name"], "app_vol_v2")
		assert.Equal(t, sc["state"], "offline")
	})

	t.Run("modify_volume delete reports deleted state, uuid, and job_uuid", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodGet, path: "/api/storage/volumes?fields=uuid&name=app_vol&svm.name=vs1",
				resp: `{"num_records":1,"records":[{"uuid":"vol-uuid-2"}]}`},
			{method: http.MethodDelete, path: "/api/storage/volumes/vol-uuid-2", status: http.StatusAccepted,
				resp: `{"job":{"uuid":"job-vol-del-1"}}`},
			{method: http.MethodGet, path: "/api/cluster/jobs/job-vol-del-1",
				resp: `{"uuid":"job-vol-del-1","state":"success"}`},
		})

		text, sc, isErr := callToolFull(t, cs, "modify_volume", map[string]any{
			"cluster_name": contractCluster,
			"operation":    "delete",
			"svm_name":     "vs1",
			"volume_name":  "app_vol",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "Volume deleted successfully")
		assert.NotNil(t, sc)
		assert.Equal(t, sc["operation"], "delete")
		assert.Equal(t, sc["uuid"], "vol-uuid-2")
		assert.Equal(t, sc["job_uuid"], "job-vol-del-1")
		assert.Equal(t, sc["state"], "deleted")
	})

	t.Run("create_snapshot and modify_snapshot restore return structured identifiers", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodGet, path: "/api/storage/volumes?fields=uuid&name=docs&svm.name=vs1",
				resp: `{"num_records":1,"records":[{"uuid":"vol-docs"}]}`},
			{method: http.MethodPost, path: "/api/storage/volumes/vol-docs/snapshots", status: http.StatusCreated,
				body: `{"name":"snap1"}`,
				resp: `{"num_records":1,"records":[{"uuid":"snap-uuid-1"}]}`},
			{method: http.MethodGet, path: "/api/storage/volumes?fields=uuid&name=docs&svm.name=vs1",
				resp: `{"num_records":1,"records":[{"uuid":"vol-docs"}]}`},
			{method: http.MethodPatch, path: "/api/storage/volumes/vol-docs", status: http.StatusAccepted,
				body: `{"restore_to":{"snapshot":{"name":"snap1"}}}`,
				resp: `{"job":{"uuid":"job-restore-1"}}`},
			{method: http.MethodGet, path: "/api/cluster/jobs/job-restore-1",
				resp: `{"uuid":"job-restore-1","state":"success"}`},
		})

		text, sc, isErr := callToolFull(t, cs, "create_snapshot", map[string]any{
			"cluster_name": contractCluster,
			"svm_name":     "vs1",
			"volume_name":  "docs",
			"name":         "snap1",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "Snapshot created successfully")
		assert.Equal(t, sc["operation"], "create")
		assert.Equal(t, sc["resource_type"], "snapshot")
		assert.Equal(t, sc["uuid"], "snap-uuid-1")
		assert.Equal(t, sc["name"], "snap1")
		assert.Equal(t, sc["volume_name"], "docs")
		assert.Equal(t, sc["svm_name"], "vs1")

		text, sc, isErr = callToolFull(t, cs, "modify_snapshot", map[string]any{
			"cluster_name": contractCluster,
			"operation":    "restore",
			"svm_name":     "vs1",
			"volume_name":  "docs",
			"name":         "snap1",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "Snapshot restored successfully")
		assert.Equal(t, sc["operation"], "restore")
		assert.Equal(t, sc["resource_type"], "snapshot")
		assert.Equal(t, sc["uuid"], "vol-docs")
		assert.Equal(t, sc["job_uuid"], "job-restore-1")
		assert.Equal(t, sc["state"], "restored")
	})

	t.Run("create_qos_policy returns uuid from ONTAP response", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodPost, path: "/api/storage/qos/policies", status: http.StatusCreated,
				body: `{"name":"gold","svm":{"name":"vs1"},"fixed":{"max_throughput_iops":5000,"min_throughput_iops":0,"capacity_shared":false}}`,
				resp: `{"num_records":1,"records":[{"uuid":"qos-uuid-1"}]}`},
		})

		text, sc, isErr := callToolFull(t, cs, "create_qos_policy", map[string]any{
			"cluster_name":        contractCluster,
			"svm_name":            "vs1",
			"name":                "gold",
			"max_throughput_iops": "5000",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "QoS Policy created successfully")
		assert.Equal(t, sc["operation"], "create")
		assert.Equal(t, sc["resource_type"], "qos_policy")
		assert.Equal(t, sc["uuid"], "qos-uuid-1")
		assert.Equal(t, sc["name"], "gold")
		assert.Equal(t, sc["svm_name"], "vs1")
		assert.Equal(t, sc["state"], "success")
	})

	t.Run("modify_lun and create_nfs_service report enabled/disabled state", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodGet, path: "/api/cluster?fields=*", resp: `{"name":"contract-cluster","uuid":"c1","version":{"generation":9,"major":16,"minor":1}}`},
			{method: http.MethodGet, path: "/api/storage/luns?fields=uuid&name=%2Fvol%2Fdoc%2Flun1&svm.name=vs1",
				resp: `{"num_records":1,"records":[{"uuid":"lun-uuid-1"}]}`},
			{method: http.MethodPatch, path: "/api/storage/luns/lun-uuid-1", body: `{"enabled":false}`},
			{method: http.MethodPost, path: "/api/protocols/nfs/services", status: http.StatusCreated,
				body: `{"svm":{"name":"vs1"},"enabled":false}`},
		})

		_, sc, isErr := callToolFull(t, cs, "modify_lun", map[string]any{
			"cluster_name": contractCluster,
			"operation":    "update",
			"svm_name":     "vs1",
			"volume_name":  "doc",
			"lun_name":     "lun1",
			"lun_update":   map[string]any{"enabled": false},
		})
		assert.False(t, isErr)
		assert.Equal(t, sc["operation"], "update")
		assert.Equal(t, sc["resource_type"], "lun")
		assert.Equal(t, sc["uuid"], "lun-uuid-1")
		assert.Equal(t, sc["lun_name"], "/vol/doc/lun1")
		assert.Equal(t, sc["state"], "offline")

		_, sc, isErr = callToolFull(t, cs, "create_nfs_service", map[string]any{
			"cluster_name": contractCluster,
			"svm_name":     "vs1",
			"enabled":      false,
		})
		assert.False(t, isErr)
		assert.Equal(t, sc["operation"], "create")
		assert.Equal(t, sc["resource_type"], "nfs_service")
		assert.Equal(t, sc["svm_name"], "vs1")
		assert.Equal(t, sc["state"], "disabled")
	})

	t.Run("create_snapmirror captures source_path, destination_path, and job_uuid", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodPost, path: "/api/snapmirror/relationships", status: http.StatusAccepted,
				body: `{"source":{"path":"src_vs:src_vol"},"destination":{"path":"dst_vs:dst_vol"},"policy":{"name":"MirrorAllSnapshots"}}`,
				resp: `{"job":{"uuid":"sm-job-1"}}`},
			{method: http.MethodGet, path: "/api/cluster/jobs/sm-job-1",
				resp: `{"uuid":"sm-job-1","state":"success"}`},
		})

		text, sc, isErr := callToolFull(t, cs, "create_snapmirror", map[string]any{
			"cluster_name":     contractCluster,
			"source.path":      "src_vs:src_vol",
			"destination.path": "dst_vs:dst_vol",
			"policy_name":      "MirrorAllSnapshots",
		})
		assert.False(t, isErr)
		assert.Contains(t, text, "SnapMirror relationship created successfully")
		assert.Equal(t, sc["operation"], "create")
		assert.Equal(t, sc["resource_type"], "snapmirror")
		assert.Equal(t, sc["source_path"], "src_vs:src_vol")
		assert.Equal(t, sc["destination_path"], "dst_vs:dst_vol")
		assert.Equal(t, sc["job_uuid"], "sm-job-1")
		assert.Equal(t, sc["state"], "success")
	})

	t.Run("failed write tool returns IsError with no StructuredContent", func(t *testing.T) {
		cs := newContractSession(t, "multiplex", []exchange{
			{method: http.MethodPost, path: "/api/protocols/nfs/services", status: http.StatusConflict,
				body: `{"svm":{"name":"vs1"},"enabled":true}`,
				resp: `{"error":{"message":"NFS server already exists","code":"3276916"}}`},
		})

		// Validation error (no ONTAP call)
		text, sc, isErr := callToolFull(t, cs, "create_nfs_service", map[string]any{
			"cluster_name": contractCluster,
			"svm_name":     "",
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "SVM name is required")
		if sc != nil {
			t.Errorf("expected nil StructuredContent on validation error, got %#v", sc)
		}

		// ONTAP HTTP error
		text, sc, isErr = callToolFull(t, cs, "create_nfs_service", map[string]any{
			"cluster_name": contractCluster,
			"svm_name":     "vs1",
		})
		assert.True(t, isErr)
		assert.Contains(t, text, "NFS server already exists")
		if sc != nil {
			t.Errorf("expected nil StructuredContent on ONTAP error, got %#v", sc)
		}
	})
}
