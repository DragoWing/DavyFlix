package handlers

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Silo-Server/silo-server/internal/nodepool"
)

// DavyFlix light transcode nodes: an administrator issues a node its own key
// in Admin → Nodes, and the node declares its configuration through the node
// control routes (internal/nodecontrol). See
// docs/architecture/transcode-nodes.md, "DavyFlix light nodes".

// NodeKeyIssuer stores a new key on a transcode node's row and returns it.
// It is the only place the key is ever returned. A proxy is
// nodepool.ErrNodeKeyNotIssuable and a missing row nodepool.ErrNodeNotFound.
type NodeKeyIssuer func(ctx context.Context, id int) (string, error)

type nodeKeyWiring struct {
	issue    NodeKeyIssuer
	registry *nodepool.KeyRegistry
}

// nodeDeclarer applies a node's own declaration to its row.
// *nodepool.AdminConfigurationStore implements it.
type nodeDeclarer interface {
	Declare(ctx context.Context, id int, input nodepool.UpdateNodeInput) (node, previous *nodepool.Node, err error)
}

// SetNodeKeyIssuance wires node key issuance.
func (h *NodeHandler) SetNodeKeyIssuance(issue NodeKeyIssuer) {
	if h != nil {
		h.keys.issue = issue
	}
}

// SetNodeKeyRegistry wires this server's credential registry, which every
// key issue reloads before it answers.
func (h *NodeHandler) SetNodeKeyRegistry(registry *nodepool.KeyRegistry) {
	if h != nil {
		h.keys.registry = registry
	}
}

// refreshNodeKeys reloads this server's credential registry after a
// committed node write, detached from the request and bounded.
func (h *NodeHandler) refreshNodeKeys(ctx context.Context, nodeID int) {
	if h.keys.registry == nil {
		return
	}
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nodePostCommitTimeout)
	defer cancel()
	if err := h.keys.registry.Refresh(refreshCtx); err != nil {
		slog.WarnContext(ctx, "node credential reload after an admin change failed; this server applies the change on its next reload",
			"component", "api", "node_id", nodeID, "error", err)
	}
}

// IssueAdminNodeKey issues or replaces a transcode node's key and returns it.
// Each call rotates: the previous key stops working on this server before
// this returns, and on other replicas with node_pool_changed.
func (h *NodeHandler) IssueAdminNodeKey(ctx context.Context, id int) (string, error) {
	if h == nil || h.keys.issue == nil {
		return "", ErrAdminNodesUnavailable
	}
	key, err := h.keys.issue(ctx, id)
	if err != nil {
		return "", err
	}
	h.refreshNodeKeys(ctx, id)
	// The pools carry key_issued, and the event moves every other replica's
	// registry to the new key.
	h.reloadPools(ctx)
	h.configurationChanged()
	return key, nil
}

// DeclareNode applies the declaration a light node sends from its
// environment (SILO_NODE_URL, SILO_NODE_NAME, …) to its row. It implements
// nodecontrol.Registrar.
func (h *NodeHandler) DeclareNode(ctx context.Context, id int, input nodepool.UpdateNodeInput) (*nodepool.Node, bool, error) {
	declarer, ok := h.configuration.(nodeDeclarer)
	if h.configuration == nil || !ok {
		return nil, false, ErrAdminNodesUnavailable
	}
	node, previous, err := declarer.Declare(ctx, id, input)
	if err != nil {
		return nil, false, err
	}
	configured := node.AdminRevision != previous.AdminRevision
	if configured {
		h.configurationChanged()
		h.refreshNodeKeys(ctx, id)
		h.reloadPools(ctx)
	}
	return node, configured || !slices.Equal(node.EnvManaged, previous.EnvManaged), nil
}
