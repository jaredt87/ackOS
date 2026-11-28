package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// FetchRef fetches one explicitly named remote branch into an ackOS-private
// tracking ref and returns the fetched commit ID. It does not update the
// repository's local branches, working tree, index, or FETCH_HEAD.
//
// The remote must be operator-configured. Callers must not derive it from an
// agent-controlled resource identifier. The private destination is stable for
// a given remote/ref pair; concurrent fetches may replace that private ref,
// but callers retain and use the immutable object ID returned by this method.
func (r *Repository) FetchRef(ctx context.Context, remote string, ref RefName) (ObjectID, error) {
	if strings.TrimSpace(remote) == "" || strings.ContainsAny(remote, "\x00\r\n") || strings.HasPrefix(remote, "-") {
		return "", fmt.Errorf("git: invalid configured remote")
	}
	if err := validateBranchRef(ref); err != nil {
		return "", err
	}

	digest := sha256.Sum256([]byte(remote + "\x00" + string(ref)))
	destination := RefName("refs/ackos/remotes/" + hex.EncodeToString(digest[:]))
	refspec := "+" + string(ref) + ":" + string(destination)
	if _, err := r.exec(ctx, []string{
		"fetch",
		"--no-tags",
		"--no-write-fetch-head",
		"--no-recurse-submodules",
		"--refmap=",
		"--",
		remote,
		refspec,
	}, nil); err != nil {
		return "", fmt.Errorf("git: fetch configured remote branch: %w", err)
	}

	tip, err := r.ReadRef(ctx, destination)
	if err != nil {
		return "", fmt.Errorf("git: read fetched remote branch: %w", err)
	}
	return tip, nil
}
