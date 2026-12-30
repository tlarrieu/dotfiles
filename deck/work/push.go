package work

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"
)

type Commit struct{ ID, Subject string }

// Push: what pushing a branch would do. To: <remote>/<branch>, of its own
// name whatever its upstream, as push.default=current has it. At: what's there
// now, "": nothing. Replaced: To's commits it doesn't have, gone once pushed
type Push struct {
	Branch, To, Tip, At string
	Commits, Replaced   []Commit // newest first
	Changed             int      // files not committed
}

// ToPush: dir's branch, or branch, checked out nowhere. As of the last fetch
func ToPush(ctx context.Context, dir, branch string) (p Push, err error) {
	here := branch == ""
	if here {
		if branch, err = git(ctx, 0, dir, "branch", "--show-current"); err != nil {
			return p, err
		}
		if branch = strings.TrimSpace(branch); branch == "" {
			return p, errors.New("on no branch (detached HEAD)")
		}
	}
	tip, err := git(ctx, 0, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return p, errors.New("no commit on " + branch)
	}
	remote := remoteOf(ctx, dir, branch)
	if _, err := git(ctx, 0, dir, "remote", "get-url", remote); err != nil {
		return p, errors.New("no remote to push to")
	}
	p = Push{Branch: branch, To: remote + "/" + branch, Tip: strings.TrimSpace(tip)}
	at, _ := git(ctx, 0, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/"+p.To)
	p.At = strings.TrimSpace(at)
	if p.At == "" {
		p.Commits, err = commits(ctx, dir, p.Tip, "--not", "--remotes="+remote)
	} else if p.Commits, err = commits(ctx, dir, p.At+".."+p.Tip); err == nil {
		p.Replaced, err = commits(ctx, dir, p.Tip+".."+p.At)
	}
	if err != nil {
		return p, err
	}
	if here {
		status, _ := git(ctx, 0, dir, "--no-optional-locks", "status", "--porcelain")
		p.Changed = strings.Count(status, "\n")
	}
	return p, nil
}

func remoteOf(ctx context.Context, dir, branch string) string {
	for _, key := range []string{"branch." + branch + ".pushRemote", "remote.pushDefault", "branch." + branch + ".remote"} {
		if r, err := git(ctx, 0, dir, "config", "--get", key); err == nil && strings.TrimSpace(r) != "." { // .: tracks a local branch
			return strings.TrimSpace(r)
		}
	}
	return "origin"
}

func commits(ctx context.Context, dir string, which ...string) ([]Commit, error) {
	out, err := git(ctx, 0, dir, append([]string{"log", "--format=%h%x09%s"}, which...)...)
	if err != nil {
		return nil, err
	}
	var all []Commit
	for l := range strings.Lines(out) {
		id, subject, _ := strings.Cut(strings.TrimSuffix(l, "\n"), "\t")
		all = append(all, Commit{id, subject})
	}
	return all, nil
}

// pushMost: hooks may run a while
const pushMost = 5 * time.Minute

// Send: p pushed, as ToPush told it: refused if the branch moved since, here
// or there
func Send(ctx context.Context, dir string, p Push) error {
	tip, _ := git(ctx, 0, dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+p.Branch)
	if strings.TrimSpace(tip) != p.Tip {
		return errors.New("new commits since: look again")
	}
	ref := "refs/heads/" + p.Branch
	args := []string{"push", "--quiet", "--porcelain", "--force-with-lease=" + ref + ":" + p.At} // At "": not there yet
	if p.At == "" {
		args = append(args, "--set-upstream")
	}
	out, err := git(ctx, pushMost, dir, append(args, strings.TrimSuffix(p.To, "/"+p.Branch), ref+":"+ref)...)
	if err != nil {
		return errors.New(cmp.Or(pushRefusal(out+"\n"+err.Error()), err.Error()))
	}
	return nil
}

// pushRefusal: the line telling why, of all git and the remote say
func pushRefusal(said string) string {
	for _, mark := range []string{"remote: error: ", "[rejected]", "[remote rejected]", "fatal: ", "error: "} {
		for l := range strings.Lines(said) {
			if _, why, ok := strings.Cut(l, mark); ok {
				return strings.TrimSpace(strings.Trim(mark, "[] ") + " " + strings.TrimSpace(why))
			}
		}
	}
	return ""
}
