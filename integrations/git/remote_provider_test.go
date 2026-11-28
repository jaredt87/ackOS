package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jaredt87/ackOS/control"
	"github.com/jaredt87/ackOS/kernel"
)

func newRemoteProviderFixture(t *testing.T) (fileFixture, string) {
	t.Helper()
	f := newFileFixture(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	cmd := exec.Command("git", "init", "--bare", "-q", remote)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	remotePushGit(t, f.root, "remote", "add", "origin", remote)
	remotePushGit(t, f.root, "push", "origin", string(testBranch)+":"+string(testBranch))
	remotePushGitDir(t, remote, "symbolic-ref", "HEAD", string(testBranch))
	return f, remote
}

func TestRemoteFileProviderControlPublishesAndVerifiesRemoteCommit(t *testing.T) {
	f, remote := newRemoteProviderFixture(t)
	provider, err := NewRemoteFileProvider(f.repo, "origin", []RefName{testBranch}, []string{"dir/file.txt"})
	if err != nil {
		t.Fatal(err)
	}
	initial, err := provider.Observe(context.Background(), control.ObserveRequest{Target: control.ResourceRef{ID: f.id}})
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("remote replacement")
	fingerprint, err := FileStateFingerprint("100644", content)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := EncodeFilePayload("100644", content)
	if err != nil {
		t.Fatal(err)
	}
	host, err := control.NewHost(kernel.NewRuntime(initial.Resource.Fingerprint, kernel.AllowPolicy{}), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := host.Register("git", provider); err != nil {
		t.Fatal(err)
	}
	result, err := host.Control(context.Background(), "git", control.ControlRequest{
		Target:  control.ResourceRef{ID: f.id, Fingerprint: initial.Resource.Fingerprint},
		Desired: control.ResourceRef{ID: f.id, Fingerprint: fingerprint},
		Payload: payload,
	})
	if err != nil {
		t.Fatalf("Control(): %v", err)
	}
	wantTip := ObjectID(resultEvidenceCommit(t, result.Execution))
	remoteTip := ObjectID(remotePushGitDir(t, remote, "rev-parse", string(testBranch)))
	if remoteTip != wantTip {
		t.Fatalf("remote tip = %s, want execution commit %s", remoteTip, wantTip)
	}
	localTip, err := f.repo.ReadRef(context.Background(), testBranch)
	if err != nil {
		t.Fatal(err)
	}
	if localTip != f.tip {
		t.Fatalf("local branch moved to %s, want unchanged %s", localTip, f.tip)
	}
	if result.Verification.Resource.Fingerprint != fingerprint {
		t.Fatalf("verified fingerprint = %q, want %q", result.Verification.Resource.Fingerprint, fingerprint)
	}
}

func TestRemoteFileProviderRejectsStaleAuthorizedTip(t *testing.T) {
	f, remote := newRemoteProviderFixture(t)
	provider, err := NewRemoteFileProvider(f.repo, "origin", []RefName{testBranch}, []string{"dir/file.txt"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := provider.Observe(context.Background(), control.ObserveRequest{Target: control.ResourceRef{ID: f.id}})
	if err != nil {
		t.Fatal(err)
	}

	concurrent := filepath.Join(t.TempDir(), "concurrent")
	cmd := exec.Command("git", "clone", "-q", remote, concurrent)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v: %s", err, out)
	}
	remotePushGit(t, concurrent, "config", "user.name", "concurrent writer")
	remotePushGit(t, concurrent, "config", "user.email", "writer@example.invalid")
	if err := os.WriteFile(filepath.Join(concurrent, "concurrent.txt"), []byte("new remote file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	remotePushGit(t, concurrent, "add", "concurrent.txt")
	remotePushGit(t, concurrent, "commit", "-m", "concurrent remote update")
	remotePushGit(t, concurrent, "push", "origin", "HEAD:"+string(testBranch))

	content := []byte("must not publish")
	fingerprint, err := FileStateFingerprint("100644", content)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := EncodeFilePayload("100644", content)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Execute(context.Background(), control.ExecuteRequest{
		ExecutionID: "stale-remote-observation",
		Target:      control.ResourceRef{ID: f.id},
		Desired:     control.ResourceRef{ID: f.id, Fingerprint: fingerprint},
		Before:      before,
		Payload:     payload,
	})
	if !errors.Is(err, control.ErrStaleObservation) {
		t.Fatalf("Execute() error = %v, want stale observation", err)
	}
}

func TestRemoteFileProviderEnforcesConfiguredBranchAndPathAllowlist(t *testing.T) {
	f, _ := newRemoteProviderFixture(t)
	provider, err := NewRemoteFileProvider(f.repo, "origin", []RefName{"refs/heads/release"}, []string{"README"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Observe(context.Background(), control.ObserveRequest{Target: control.ResourceRef{ID: f.id}}); err == nil {
		t.Fatal("remote provider accepted a resource outside its branch/path allowlist")
	}
}

func TestRemoteFileProviderRejectsRemoteURLChange(t *testing.T) {
	f, _ := newRemoteProviderFixture(t)
	provider, err := NewRemoteFileProvider(f.repo, "origin", []RefName{testBranch}, []string{"dir/file.txt"})
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.git")
	if out, err := exec.Command("git", "init", "--bare", "-q", other).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	remotePushGit(t, f.root, "remote", "set-url", "origin", other)
	if _, err := provider.Observe(context.Background(), control.ObserveRequest{Target: control.ResourceRef{ID: f.id}}); err == nil {
		t.Fatal("provider accepted a changed configured remote URL")
	}
}
