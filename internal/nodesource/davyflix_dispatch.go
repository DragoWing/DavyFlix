package nodesource

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix light transcode nodes.
//
// DavyFlix runs two kinds of transcode node side by side. A node that still
// holds the database, Redis and the shared secret (MODE=transcode with
// DATABASE_URL) approves its own inputs against the catalog, as it always
// has. A light node (MODE=transcode with SILO_CORE_URL and SILO_NODE_KEY)
// holds none of them: the API server mints a source grant for every local
// file it sends it, and it reads a virtual (AIOStreams) stream through the
// API server's relay route. The API server tells the two apart by the key: a
// transcode node with a key issued is a light node.

// ThinNodes answers, from memory, which transcode nodes are light nodes.
// *nodepool.KeyRegistry implements it.
type ThinNodes interface {
	// TranscodeNodeForURL returns the id and key of the keyed transcode node
	// registered at nodeURL.
	TranscodeNodeForURL(nodeURL string) (id int, key string, ok bool)
	// HasKey reports whether transcode node id has a key.
	HasKey(id int) bool
}

type dispatchAuthority struct {
	nodes  ThinNodes
	grants *Grants
}

var dispatch atomic.Pointer[dispatchAuthority]

// SetDispatchAuthority installs the API server's light-node authority: which
// nodes are light nodes, and the grants it mints for them. Nil nodes removes
// it, after which no grant is minted.
func SetDispatchAuthority(nodes ThinNodes, grants *Grants) {
	if nodes == nil || grants == nil {
		dispatch.Store(nil)
		return
	}
	dispatch.Store(&dispatchAuthority{nodes: nodes, grants: grants})
}

// ErrNoFileForGrant is returned when a light node is sent a local file the
// dispatcher named no media file for.
var ErrNoFileForGrant = errors.New("nodesource: a light transcode node needs the media file id of a local input")

// GrantForNodeURL mints the source grant a transcode start to the node at
// nodeURL carries. It returns "" when the node is not a light node, or when
// input is not a local file (a relay or HTTP URL, which a light node reads
// through the API server's relay route instead).
func GrantForNodeURL(ctx context.Context, nodeURL string, mediaFileID int, input string) (string, error) {
	authority := dispatch.Load()
	if authority == nil || !localInput(input) {
		return "", nil
	}
	nodeID, _, ok := authority.nodes.TranscodeNodeForURL(nodeURL)
	if !ok {
		return "", nil
	}
	if mediaFileID <= 0 {
		return "", ErrNoFileForGrant
	}
	return authority.grants.ForFile(ctx, nodeID, &models.MediaFile{ID: mediaFileID, FilePath: input})
}

// ThinNodeGranter is the FileGranter background node work (trickplay,
// chapter thumbnails, download preparation, subtitle sync samples) is given:
// it mints a grant only for a light node and a local file, so the nodes that
// approve their own inputs keep working exactly as before.
type ThinNodeGranter struct{}

// ForFile implements FileGranter.
func (ThinNodeGranter) ForFile(ctx context.Context, nodeID int, file *models.MediaFile) (string, error) {
	authority := dispatch.Load()
	if authority == nil || file == nil || !localInput(file.FilePath) || !authority.nodes.HasKey(nodeID) {
		return "", nil
	}
	return authority.grants.ForFile(ctx, nodeID, file)
}

func localInput(input string) bool {
	input = strings.TrimSpace(input)
	return input != "" && !strings.Contains(input, "://") && plainAbsolutePath(input)
}

// PathVirtualRelay is the API server's route a light node reads a virtual
// stream through: the API server's loopback relay path (/source/<token>/<name>)
// is appended to it, and the URL carries the node's signature (RelayURL).
const PathVirtualRelay = "/api/internal/nodes/relay"

// relayURLLifetime bounds how long a relay URL a light node signs stays
// valid: the longest a job holds one source (MaxGrantAge).
const relayURLLifetime = MaxGrantAge

// Query parameters of a signed relay URL.
const (
	relayParamNode    = "dfn"
	relayParamExpires = "dfe"
	relayParamSig     = "dfs"
)

// IsRelaySourceURL reports whether input is an API server's loopback relay
// URL for a virtual stream (http://127.0.0.1:<port>/source/<token>/<name>),
// and returns its path.
func IsRelaySourceURL(input string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(input))
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return "", false
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return "", false
	}
	if !validRelayPath(u.EscapedPath()) {
		return "", false
	}
	return u.EscapedPath(), true
}

// validRelayPath reports whether escaped is /source/<token>/<name...> with
// no dot segments and no encoded separators.
func validRelayPath(escaped string) bool {
	if strings.ContainsRune(escaped, 0) {
		return false
	}
	lower := strings.ToLower(escaped)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%00") {
		return false
	}
	for _, segment := range strings.Split(escaped, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	if path.Clean(escaped) != escaped {
		return false
	}
	rest, ok := strings.CutPrefix(escaped, "/source/")
	if !ok {
		return false
	}
	token, name, ok := strings.Cut(rest, "/")
	return ok && token != "" && name != ""
}

// RelayURL is the URL a light node gives FFmpeg for the API server's relay
// path relayPath: coreURL's relay route, signed with the node's own key for
// relayURLLifetime. FFmpeg cannot sign a request, so the signature travels in
// the query; it binds the path, the node and the expiry.
func RelayURL(coreURL string, nodeID int, nodeKey, relayPath string, now time.Time) (string, error) {
	if !validRelayPath(relayPath) {
		return "", errors.New("nodesource: not a relay source path")
	}
	base := strings.TrimRight(strings.TrimSpace(coreURL), "/")
	if base == "" || nodeID <= 0 || nodeKey == "" {
		return "", errors.New("nodesource: no core URL or node key for a relay URL")
	}
	expires := strconv.FormatInt(now.Add(relayURLLifetime).Unix(), 10)
	query := url.Values{}
	query.Set(relayParamNode, strconv.Itoa(nodeID))
	query.Set(relayParamExpires, expires)
	query.Set(relayParamSig, relaySignature(nodeKey, nodeID, relayPath, expires))
	return base + PathVirtualRelay + relayPath + "?" + query.Encode(), nil
}

// VerifyRelayRequest checks a relay route request: relayPath is the path
// below PathVirtualRelay and query its query. keyFor returns a node's key. It
// returns the verified node id.
func VerifyRelayRequest(relayPath string, query url.Values, keyFor func(nodeID int) (string, error), now time.Time) (int, bool) {
	if !validRelayPath(relayPath) {
		return 0, false
	}
	nodeID, err := strconv.Atoi(query.Get(relayParamNode))
	if err != nil || nodeID <= 0 {
		return 0, false
	}
	expires := query.Get(relayParamExpires)
	exp, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || !now.Before(time.Unix(exp, 0)) || time.Unix(exp, 0).After(now.Add(relayURLLifetime+time.Minute)) {
		return 0, false
	}
	key, err := keyFor(nodeID)
	if err != nil || key == "" {
		return 0, false
	}
	want := relaySignature(key, nodeID, relayPath, expires)
	if !hmac.Equal([]byte(want), []byte(query.Get(relayParamSig))) {
		return 0, false
	}
	return nodeID, true
}

func relaySignature(nodeKey string, nodeID int, relayPath, expires string) string {
	mac := hmac.New(sha256.New, []byte("davyflix/node-relay/v1\x00"+nodeKey))
	mac.Write([]byte(strconv.Itoa(nodeID) + "\n" + relayPath + "\n" + expires))
	return hex.EncodeToString(mac.Sum(nil))
}
