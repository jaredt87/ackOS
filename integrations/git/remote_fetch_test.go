package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFetchRefReadsRemoteTipWithoutChangingLocalBranchOrWorktree(t *testing.T) {
	work, remote, repo, before := remotePushFixture(t)

	concurrent := filepath.Join(t.TempDir(), "concurrent")
	cmd := exec.Command("git", "clone", "-q", remote, concurrent)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v: %s", err, out)
	}
	remotePushGit(t, concurrent, "config", "user.name", "concurrent writer")
	remotePushGit(t, concurrent, "config", "user.email", "writer@example.invalid")
	if err := os.WriteFile(filepath.Join(concurrent, "tracked.txt"), []byte("remote update\n"), 0600); err != nil {
		t.Fatal(err)
	}
	remotePushGit(t, concurrent, "commit", "-am", "remote update")
	remoteTip := ObjectID(remotePushGit(t, concurrent, "rev-parse", "HEAD"))
	remotePushGit(t, concurrent, "push", "origin", "HEAD:refs/heads/main")

	// A dirty worktree is intentional: fetching must not touch it or the index.
	localPath := filepath.Join(work, "tracked.txt")
	if err := os.WriteFile(localPath, []byte("local uncommitted change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := repo.FetchRef(context.Background(), remote, RefName("refs/heads/main"))
	if err != nil {
		t.Fatalf("FetchRef: %v", err)
	}
	if got != remoteTip {
		t.Fatalf("fetched tip = %s, want remote tip %s", got, remoteTip)
	}
	localTip, err := repo.ReadRef(context.Background(), RefName("refs/heads/main"))
	if err != nil {
		t.Fatal(err)
	}
	if localTip != before {
		t.Fatalf("local branch tip = %s, want unchanged %s", localTip, before)
	}
	content, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "local uncommitted change\n" {
		t.Fatalf("working tree content changed: %q", content)
	}
	if gotCommit, err := repo.ReadCommit(context.Background(), got); err != nil || gotCommit.ID != remoteTip {
		t.Fatalf("fetched commit is not available locally: commit=%+v err=%v", gotCommit, err)
	}
}

func TestFetchRefRejectsInvalidInputs(t *testing.T) {
	_, remote, repo, before := remotePushFixture(t)
	for _, tc := range []struct {
		name   string
		remote string
		ref    RefName
	}{
		{name: "empty remote", remote: " ", ref: "refs/heads/main"},
		{name: "option remote", remote: "--upload-pack=bad", ref: "refs/heads/main"},
		{name: "remote with newline", remote: remote + "\ninvalid", ref: "refs/heads/main"},
		{name: "short ref", remote: remote, ref: "main"},
		{name: "tag ref", remote: remote, ref: "refs/tags/release"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := repo.FetchRef(context.Background(), tc.remote, tc.ref); err == nil {
				t.Fatalf("FetchRef returned %s without rejecting invalid input", got)
			}
		})
	}
	if got, err := repo.ReadRef(context.Background(), RefName("refs/heads/main")); err != nil || got != before {
		t.Fatalf("local branch changed after invalid fetches: tip=%s err=%v", got, err)
	}
}

func TestFetchRefHonorsCanceledContext(t *testing.T) {
	_, remote, repo, _ := remotePushFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := repo.FetchRef(ctx, remote, RefName("refs/heads/main")); err == nil {
		t.Fatal("FetchRef succeeded with a canceled context")
	}
}
