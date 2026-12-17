package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestNodeGroupsLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "pharos.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	n1, err := st.CreateNode(ctx, NodeUpsertInput{Name: "jp-1", GroupName: "日本线路"})
	if err != nil {
		t.Fatalf("create n1: %v", err)
	}
	n2, err := st.CreateNode(ctx, NodeUpsertInput{Name: "sg-1"})
	if err != nil {
		t.Fatalf("create n2: %v", err)
	}

	// Auto-created group from CreateNode.
	groups, err := st.ListNodeGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].Name != "日本线路" || groups[0].NodeCount != 1 {
		t.Fatalf("unexpected initial groups: %+v err=%v", groups, err)
	}

	// Create a new group with explicit sort order and assign n2 to it.
	g2, err := st.CreateNodeGroup(ctx, "新加坡", -1, []string{n2.ID})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if g2.NodeCount != 1 {
		t.Fatalf("expected node_count=1, got %d", g2.NodeCount)
	}

	// Duplicate name returns ErrConflict.
	if _, err := st.CreateNodeGroup(ctx, "新加坡", 0, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Ordered names respect sort_order (-1 before 0).
	names, err := st.ListOrderedGroupNames(ctx)
	if err != nil || len(names) != 2 || names[0] != "新加坡" || names[1] != "日本线路" {
		t.Fatalf("unexpected ordered names: %+v err=%v", names, err)
	}

	// Rename g2 and move both n1 and n2 into it.
	members := []string{n1.ID, n2.ID}
	updated, err := st.UpdateNodeGroup(ctx, g2.ID, "亚太节点", 1, &members)
	if err != nil {
		t.Fatalf("update group: %v", err)
	}
	if updated.Name != "亚太节点" || updated.NodeCount != 2 {
		t.Fatalf("unexpected updated group: %+v", updated)
	}
	got1, _ := st.GetNode(ctx, n1.ID, false)
	if got1.GroupName != "亚太节点" {
		t.Fatalf("expected n1 in 亚太节点, got %q", got1.GroupName)
	}

	// Batch assign n2 back to 日本线路.
	affected, err := st.BatchAssignNodeGroup(ctx, []string{n2.ID}, "日本线路")
	if err != nil || affected != 1 {
		t.Fatalf("batch assign: affected=%d err=%v", affected, err)
	}

	// Delete 亚太节点 -> n1 becomes ungrouped, not deleted.
	if err := st.DeleteNodeGroup(ctx, updated.ID); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	got1After, err := st.GetNode(ctx, n1.ID, false)
	if err != nil {
		t.Fatalf("n1 should still exist: %v", err)
	}
	if got1After.GroupName != "" {
		t.Fatalf("expected n1 ungrouped, got %q", got1After.GroupName)
	}
}
