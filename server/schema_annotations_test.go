package server

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/netapp/ontap-mcp/assert"
)

func TestToolTitle(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"ontap_get", "ONTAP GET"},
		{"list_registered_clusters", "List Registered Clusters"},
		{"list_qos_policies", "List QoS Policies"},
		{"create_nfs_service", "Create NFS Service"},
		{"modify_cifs_share", "Modify CIFS Share"},
		{"create_dns_config", "Create DNS Config"},
		{"create_lun", "Create LUN"},
		{"modify_lun_map", "Modify LUN Map"},
		{"create_nvme_namespace", "Create NVMe Namespace"},
		{"create_iscsi_service", "Create iSCSI Service"},
		{"modify_fc_interface", "Modify FC Interface"},
		{"create_ip_interface", "Create IP Interface"},
		{"create_igroup", "Create IGroup"},
		{"modify_snapmirror", "Modify SnapMirror"},
		{"create_svm_peer", "Create SVM Peer"},
		{"modify_schedule_in_snapshot_policy", "Modify Schedule in Snapshot Policy"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, toolTitle(tt.name), tt.want)
		})
	}
}

func TestSchemaForInvalidNumericTags(t *testing.T) {
	type badMin struct {
		Count int `json:"count" minimum:"not-a-number"`
	}
	_, err := schemaFor[badMin]()
	assert.NotNil(t, err)

	type badMax struct {
		Count int `json:"count" maximum:"nope"`
	}
	_, err = schemaFor[badMax]()
	assert.NotNil(t, err)
}

func TestToolAnnotationsAndSchemas(t *testing.T) {
	for _, mode := range []string{"multiplex", "legacy"} {
		t.Run("mode="+mode, func(t *testing.T) {
			cs := newContractSession(t, mode, nil)
			res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			if len(res.Tools) == 0 {
				t.Fatal("expected registered tools")
			}

			byName := make(map[string]*mcp.Tool, len(res.Tools))
			for _, tl := range res.Tools {
				byName[tl.Name] = tl

				if tl.Title == "" {
					t.Errorf("tool %s: missing Title", tl.Name)
				}
				if tl.Annotations == nil {
					t.Errorf("tool %s: missing Annotations", tl.Name)
					continue
				}
				assert.Equal(t, tl.Annotations.Title, tl.Title)
				if tl.Annotations.OpenWorldHint == nil {
					t.Errorf("tool %s: missing OpenWorldHint", tl.Name)
				} else if *tl.Annotations.OpenWorldHint {
					t.Errorf("tool %s: OpenWorldHint = true, want false", tl.Name)
				}
			}

			// Verify OutputSchema is populated for structured-output tools.
			for _, name := range []string{"list_registered_clusters", "list_qos_policies", "create_volume", "create_snapshot", "create_nfs_service"} {
				tl := byName[name]
				if tl == nil {
					t.Fatalf("tool %s not registered in mode %s", name, mode)
				}
				if tl.OutputSchema == nil {
					t.Errorf("tool %s: expected non-nil OutputSchema", name)
				}
			}
		})
	}
}

func TestGeneratedToolInputSchemas(t *testing.T) {
	cs := newContractSession(t, "multiplex", nil)
	res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	tools := make(map[string]map[string]any, len(res.Tools))
	for _, tl := range res.Tools {
		raw, err := json.Marshal(tl.InputSchema)
		if err != nil {
			t.Fatalf("marshal InputSchema for %s: %v", tl.Name, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal InputSchema for %s: %v", tl.Name, err)
		}
		tools[tl.Name] = m
	}

	prop := func(toolName, field string) map[string]any {
		t.Helper()
		schema, ok := tools[toolName]
		if !ok {
			t.Fatalf("tool %s not found", toolName)
		}
		props, _ := schema["properties"].(map[string]any)
		p, ok := props[field].(map[string]any)
		if !ok {
			t.Fatalf("tool %s: property %q not found in %v", toolName, field, props)
		}
		return p
	}

	nestedProp := func(toolName, parent, field string) map[string]any {
		t.Helper()
		p := prop(toolName, parent)
		if props, ok := p["properties"].(map[string]any); ok {
			if sub, ok := props[field].(map[string]any); ok {
				return sub
			}
		}
		t.Fatalf("tool %s: nested property %s.%s not found in %#v", toolName, parent, field, p)
		return nil
	}

	assertEnum := func(p map[string]any, want []string) {
		t.Helper()
		raw, ok := p["enum"].([]any)
		if !ok {
			t.Fatalf("expected enum array, got %#v", p["enum"])
		}
		got := make([]string, len(raw))
		for i, v := range raw {
			s, ok := v.(string)
			if !ok {
				t.Fatalf("enum item %d is not string: %#v", i, v)
			}
			got[i] = s
		}
		assert.Equal(t, got, want)
	}

	assertBoolType := func(p map[string]any) {
		t.Helper()
		if s, ok := p["type"].(string); ok {
			assert.Equal(t, s, "boolean")
			return
		}
		types, ok := p["type"].([]any)
		if !ok {
			t.Fatalf("expected boolean type, got %#v", p["type"])
		}
		var strs []string
		for _, v := range types {
			if s, ok := v.(string); ok {
				strs = append(strs, s)
			}
		}
		assert.True(t, slices.Contains(strs, "boolean"))
	}

	// Q4 ontap_get schema checks: order_by, count_only, max_records bounds.
	maxRec := prop("ontap_get", "max_records")
	assert.Equal[any](t, maxRec["minimum"], float64(1))
	assert.Equal[any](t, maxRec["maximum"], float64(1000))
	assertBoolType(prop("ontap_get", "count_only"))
	assert.Equal(t, prop("ontap_get", "order_by")["type"], "string")

	// Q5 enums and real booleans across key tools.
	assertEnum(prop("modify_volume", "operation"), []string{"update", "delete"})
	assertEnum(prop("create_volume", "style"), []string{"flexvol", "flexgroup"})
	assertEnum(prop("create_volume", "granular_data"), []string{"disabled", "basic", "advanced"})
	assertEnum(prop("create_volume", "guarantee.type"), []string{"volume", "none", "file"})
	assertEnum(prop("create_volume", "type"), []string{"rw", "dp", "ls"})
	assertEnum(prop("create_volume", "tiering.policy"), []string{"none", "snapshot-only", "snapshot_only", "auto", "all"})
	assertEnum(nestedProp("modify_volume", "volume_update", "state"), []string{"online", "offline", "restricted"})
	volumeUpdate := prop("modify_volume", "volume_update")
	volumeUpdateProps, ok := volumeUpdate["properties"].(map[string]any)
	assert.True(t, ok)
	autosizeProp, ok := volumeUpdateProps["autosize"].(map[string]any)
	assert.True(t, ok)
	autosizeProps, ok := autosizeProp["properties"].(map[string]any)
	assert.True(t, ok)
	assertEnum(autosizeProps["mode"].(map[string]any), []string{"grow", "grow_shrink", "off"})

	assertBoolType(prop("create_nfs_service", "enabled"))
	assertBoolType(prop("create_nfs_service", "v3_enabled"))
	assertBoolType(prop("create_nfs_service", "v40_enabled"))
	assertBoolType(prop("create_nfs_service", "v41_enabled"))
	assertBoolType(prop("create_nfs_service", "v41_pnfs_enabled"))
	assertBoolType(prop("create_nfs_service", "v41_trunking_enabled"))
	assertBoolType(prop("create_nfs_service", "rdma_enabled"))
	assertBoolType(prop("create_nfs_service", "v42_enabled"))

	assertBoolType(nestedProp("modify_lun", "lun_update", "enabled"))
	assertEnum(prop("modify_lun", "operation"), []string{"update", "delete"})
	assertEnum(prop("create_lun", "os_type"), []string{"aix", "esxi", "hpux", "hyper_v", "linux", "netware", "openvms", "solaris", "vmware", "windows", "windows_2008", "windows_gpt", "xen"})

	assertEnum(prop("create_igroup", "protocol"), []string{"fcp", "iscsi", "mixed"})
	assertEnum(prop("create_fc_interface", "data_protocol"), []string{"fcp", "fc_nvme"})
	assertBoolType(nestedProp("modify_fc_interface", "fc_interface_update", "enabled"))
	assertBoolType(prop("create_nvme_service", "enabled"))
	assertBoolType(nestedProp("modify_iscsi_service", "iscsi_service_update", "enabled"))
	assertBoolType(nestedProp("modify_snapshot_policy", "snapshot_policy_update", "enabled"))

	assertEnum(prop("create_qos_policy", "expected_iops_allocation"), []string{"allocated_space", "used_space"})
	assertEnum(prop("create_qos_policy", "peak_iops_allocation"), []string{"allocated_space", "used_space"})
	assertEnum(prop("create_qos_policy", "block_size"), []string{"any", "512", "1024", "4096"})
	assertEnum(prop("list_qos_policies", "policy_type"), []string{"fixed", "adaptive"})

	assertEnum(prop("modify_snapmirror", "operation"), []string{"update", "delete"})
	assertEnum(nestedProp("modify_snapmirror", "snapmirror_update", "snapmirror_operation"), []string{"initialize", "break", "resync", "pause", "quiesce", "resume"})

	// Slice item enum on create_svm_peer.applications.
	appsProp := prop("create_svm_peer", "applications")
	items, ok := appsProp["items"].(map[string]any)
	assert.True(t, ok)
	assertEnum(items, []string{"snapmirror", "file_copy", "lun_copy", "flexcache"})
}
