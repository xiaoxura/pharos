package server

import (
	"errors"
	"net/http"

	"github.com/xiaoxura/pharos/internal/store"
)

func (s *Server) handleAdminListNodeGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.store.ListNodeGroups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load node groups")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleAdminCreateNodeGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string   `json:"name"`
		SortOrder int      `json:"sort_order"`
		NodeIDs   []string `json:"node_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	g, err := s.store.CreateNodeGroup(r.Context(), req.Name, req.SortOrder, req.NodeIDs)
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "分组名称已存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleAdminUpdateNodeGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name      string    `json:"name"`
		SortOrder int       `json:"sort_order"`
		NodeIDs   *[]string `json:"node_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	g, err := s.store.UpdateNodeGroup(r.Context(), id, req.Name, req.SortOrder, req.NodeIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node group not found")
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "分组名称已存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleAdminDeleteNodeGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.store.DeleteNodeGroup(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "node group not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete node group")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminBatchAssignGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeIDs   []string `json:"node_ids"`
		GroupName string   `json:"group_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	if len(req.NodeIDs) == 0 {
		writeError(w, http.StatusBadRequest, "请先选择至少一个节点")
		return
	}
	updated, err := s.store.BatchAssignNodeGroup(r.Context(), req.NodeIDs, req.GroupName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated})
}
