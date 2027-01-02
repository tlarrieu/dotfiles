package main

import (
	"context"
	"deck/editor"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"deck/agentd/wire"
	"deck/agents"
	codecheck "deck/check"
	"deck/github"
	"deck/linear"
	"deck/sentry"
	"deck/settings"
	"deck/work"
)

// native: the shell helpers deck runs in-process, ported to Go; each prints
// what its shell one did. A helper not here fails.
var native = map[string]func(a args) (string, error){
	// GitHub (deck/github)
	"github_pr_details": gh(func(c *github.Client, a args) (string, error) {
		return marshal(c.PRDetails(a.ctx, github.Env(), a.at(0), a.number(1), a.at(2)))
	}),
	"github_noise": gh(func(c *github.Client, a args) (string, error) {
		return githubNoise(a.at(0), func() (string, error) { return c.Gitattributes(a.ctx, a.at(0)) })
	}),
	"github_viewed": gh(func(c *github.Client, a args) (string, error) {
		return marshal(c.PRViewed(a.ctx, a.at(0), a.number(1)))
	}),
	"github_mark_viewed": gh(func(c *github.Client, a args) (string, error) {
		return "", c.MarkViewed(a.ctx, a.at(0), a.at(1), a.at(2) != "off")
	}),
	"github_pr_diff":     gh(func(c *github.Client, a args) (string, error) { return c.PRDiff(a.ctx, a.at(0), a.number(1)) }),
	"github_pr_head_oid": gh(func(c *github.Client, a args) (string, error) { return c.PRHeadOid(a.ctx, a.at(0), a.number(1)) }),
	"github_pr_head": gh(func(c *github.Client, a args) (string, error) {
		return marshal(c.PRHead(a.ctx, a.at(0), a.number(1)))
	}),
	"github_acknowledge": gh(func(c *github.Client, a args) (string, error) {
		return c.Acknowledge(a.ctx, github.Env(), a.at(0), a.number(1), int64(a.number(2)))
	}),
	"github_unacknowledge":       func(a args) (string, error) { return github.Unacknowledge(a.at(0), a.number(1)) },
	"github_acknowledge_mention": func(a args) (string, error) { return "", github.AcknowledgeMention(a.at(0)) },
	"github_comment": gh(func(c *github.Client, a args) (string, error) {
		return c.Comment(a.ctx, a.at(0), a.number(1), a.at(2))
	}),
	"github_edit_comment": gh(func(c *github.Client, a args) (string, error) { return "", c.EditComment(a.ctx, a.at(0), a.at(1)) }),
	"github_resolve": gh(func(c *github.Client, a args) (string, error) {
		return "", c.Resolve(a.ctx, a.at(0), a.at(1) != "false")
	}),
	"github_hide": gh(func(c *github.Client, a args) (string, error) { return "", c.Hide(a.ctx, a.at(0), a.at(1)) }),
	"github_edit_pr": gh(func(c *github.Client, a args) (string, error) {
		return "", c.EditPR(a.ctx, a.at(0), a.number(1), a.at(2), a.at(3), a.at(4))
	}),
	"github_react": gh(func(c *github.Client, a args) (string, error) {
		return "", c.React(a.ctx, a.at(0), a.at(1), a.at(2) != "false")
	}),
	"github_submit_review": gh(func(c *github.Client, a args) (string, error) {
		return c.SubmitReview(a.ctx, a.at(0), a.number(1), a.at(2), a.at(3), a.at(4))
	}),
	"github_discard_review": gh(func(c *github.Client, a args) (string, error) {
		return "", c.DiscardReview(a.ctx, a.at(0), a.number(1))
	}),
	"github_draft_comment": gh(func(c *github.Client, a args) (string, error) {
		return c.DraftComment(a.ctx, a.at(0), a.number(1), a.at(2), a.at(3), a.at(4), a.at(5), a.at(6), a.at(7))
	}),
	"github_draft_reply": gh(func(c *github.Client, a args) (string, error) {
		return c.DraftReply(a.ctx, a.at(0), a.number(1), a.at(2), a.at(3))
	}),
	"github_delete_comment": gh(func(c *github.Client, a args) (string, error) { return "", c.DeleteComment(a.ctx, a.at(0)) }),
	"github_edit_draft":     gh(func(c *github.Client, a args) (string, error) { return "", c.EditDraft(a.ctx, a.at(0), a.at(1)) }),
	"github_ready": gh(func(c *github.Client, a args) (string, error) {
		return "", c.Ready(a.ctx, a.at(0), a.number(1), a.at(2) == "undo")
	}),
	"github_close": gh(func(c *github.Client, a args) (string, error) {
		return "", c.Close(a.ctx, a.at(0), a.number(1), a.at(2) == "reopen")
	}),
	"github_review_requests": gh(func(c *github.Client, a args) (string, error) {
		l, err := c.ReviewRequests(a.ctx, a.at(0), a.number(1))
		return strings.Join(l, "\n"), err
	}),
	"github_request_reviews": gh(func(c *github.Client, a args) (string, error) {
		return "", c.RequestReviews(a.ctx, a.at(0), a.number(1), a.commas(2), a.commas(3))
	}),
	"github_people": gh(func(c *github.Client, a args) (string, error) {
		l, err := c.People(a.ctx, a.at(0), a.at(1) == "mine", settings.Load().GitHub.Bots)
		return strings.Join(l, "\n"), err
	}),
	"github_job_log": gh(func(c *github.Client, a args) (string, error) { return c.JobLog(a.ctx, a.at(0), a.at(1)) }),
	"toggle_queue": gh(func(c *github.Client, a args) (string, error) {
		return c.ToggleQueue(a.ctx, a.at(0), a.number(1), a.at(2) == "in")
	}),
	"queue_concerns": gh(func(c *github.Client, a args) (string, error) {
		return strings.Join(c.QueueConcerns(a.ctx, github.Env(), a.list), "\n"), nil
	}),
	// Clones and the work in them (deck/work)
	"github_clone":       func(a args) (string, error) { return work.Clone(a.ctx, a.at(0)) },
	"github_prefetch_pr": func(a args) (string, error) { return "", work.Prefetch(a.ctx, a.at(0), a.at(1), a.at(2)) },
	"github_prune_pr_refs": func(a args) (string, error) {
		return strings.Join(work.PrunePRRefs(a.ctx, a.list), "\n"), nil
	},
	"work_code": func(a args) (string, error) {
		return marshal(work.CodeOf(a.ctx, a.at(0), a.at(1), a.at(2), a.at(3), a.list[min(4, len(a.list)):]...))
	},
	"pr_code": func(a args) (string, error) {
		reviewed := func() (string, error) {
			c, err := github.Default()
			if err != nil {
				return "", err
			}
			return c.LastReviewed(a.ctx, a.at(0), a.number(1))
		}
		if !strings.HasPrefix(a.at(2), "pull:") { // mine: comments on it aren't a review of it
			reviewed = nil
		}
		return marshal(work.PRCode(a.ctx, a.at(0), a.at(1), a.at(2), a.at(3), a.at(4), reviewed))
	},
	"work_mark": func(a args) (string, error) { return work.Mark(a.ctx, a.at(0), a.at(1), a.at(2), a.at(3)) },
	"work_uncommitted": func(a args) (string, error) {
		return marshal(work.Uncommitted(a.ctx, a.at(0)))
	},
	"work_checkout": func(a args) (string, error) { return marshal(work.CheckoutOf(a.ctx, a.at(0)), nil) },
	"work_to_push":  func(a args) (string, error) { return marshal(work.ToPush(a.ctx, a.at(0), a.at(1))) },
	"work_push": func(a args) (string, error) {
		var p work.Push
		if err := json.Unmarshal([]byte(a.at(1)), &p); err != nil {
			return "", err
		}
		return "", work.Send(a.ctx, a.at(0), p)
	},
	// My code checked before its push (deck/check), by the daemon
	"check_start": func(a args) (string, error) { return checkStart(a.at(0), a.at(1), a.at(2)) },
	"check_read":  func(a args) (string, error) { return marshal(codecheck.Read(a.at(0))) },
	"check_tree":  func(a args) (string, error) { return checkTree(a.at(0)) },
	"check_stop": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "check-stop", Dir: a.at(0)})
	},
	"work_to_default": func(a args) (string, error) {
		return work.ToDefault(a.ctx, a.at(0))
	},
	"work_delete_branch": func(a args) (string, error) { return "", work.DeleteBranch(a.ctx, a.at(0), a.at(1), a.at(2)) },
	"git_fresh_default":  func(a args) (string, error) { return work.FreshDefault(a.ctx, a.at(0)) },
	// Sentry (deck/sentry)
	"sentry_issue": withSentry("sentry_issue", func(c *sentry.Client, a args) (string, error) { return c.Issue(a.ctx, a.at(0)) }),
	"sentry_issue_event": withSentry("sentry_issue_event", func(c *sentry.Client, a args) (string, error) {
		return c.IssueEvent(a.ctx, a.at(0))
	}),
	"sentry_assignees": withSentry("sentry_assignees", func(c *sentry.Client, a args) (string, error) {
		l, err := c.Assignees(a.ctx)
		return strings.Join(l, "\n"), err
	}),
	"sentry_update": withSentry("sentry_update", func(c *sentry.Client, a args) (string, error) {
		return "", c.Update(a.ctx, a.at(0), a.at(1))
	}),
	// Linear, through the MCP portal (deck/linear)
	"linear_issue":        func(a args) (string, error) { return linear.Issue(a.ctx, a.at(0)) },
	"linear_project":      func(a args) (string, error) { return linear.Project(a.ctx, a.at(0)) },
	"linear_save_project": func(a args) (string, error) { return linear.SaveProject(a.ctx, a.at(0), a.at(1)) },
	"linear_describe_project": func(a args) (string, error) {
		return linear.DescribeProject(a.ctx, a.at(0), a.at(1), a.at(2))
	},
	"linear_update_project": func(a args) (string, error) { return linear.UpdateProject(a.ctx, a.at(0), a.at(1), a.at(2)) },
	"linear_project_states": func(a args) (string, error) { return linear.ProjectStates(a.ctx) },
	"linear_project_labels": func(a args) (string, error) { return linear.ProjectLabels(a.ctx, a.at(0)) },
	"linear_save":           func(a args) (string, error) { return linear.Save(a.ctx, a.at(0), a.at(1)) },
	"linear_create":         func(a args) (string, error) { return linear.Create(a.ctx, a.at(0)) },
	"linear_delete":         func(a args) (string, error) { return "", linear.Delete(a.ctx, a.at(0)) },
	"linear_restore":        func(a args) (string, error) { return "", linear.Restore(a.ctx, a.at(0)) },
	"linear_describe":       func(a args) (string, error) { return linear.Describe(a.ctx, a.at(0), a.at(1), a.at(2)) },
	"linear_comment":        func(a args) (string, error) { return linear.Comment(a.ctx, a.at(0), a.at(1), a.at(2)) },
	"linear_edit_comment":   func(a args) (string, error) { return linear.EditComment(a.ctx, a.at(0), a.at(1)) },
	"linear_labels":         func(a args) (string, error) { return linear.Labels(a.ctx, a.at(0)) },
	"linear_members":        func(a args) (string, error) { return linear.Members(a.ctx, a.at(0)) },
	"linear_states":         func(a args) (string, error) { return linear.States(a.ctx, a.at(0)) },
	"linear_acknowledge":    func(a args) (string, error) { return "", linear.Acknowledge(a.at(0), a.at(1)) },
	"linear_unacknowledge": func(a args) (string, error) {
		return "", linear.Unacknowledge(a.at(0), a.list[min(1, len(a.list)):]...)
	},
	// The agents (deck/agents)
	"agent_prompt": func(a args) (string, error) { // its text, then images
		return "", wire.Do(wire.Request{Do: "prompt", Agent: a.at(0), Prompt: a.at(1), Images: a.list[min(2, len(a.list)):]})
	},
	"agent_answer": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "answer", Agent: a.at(0), Asked: a.at(1), Decision: json.RawMessage(a.at(2))})
	},
	"agent_interrupt": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "interrupt", Agent: a.at(0)})
	},
	"agent_shell": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "shell", Agent: a.at(0), Prompt: a.at(1)})
	},
	"agent_set": func(a args) (string, error) { // its model, its mode, its effort
		return "", wire.Do(wire.Request{Do: "set", Agent: a.at(0), What: a.at(1), Value: a.at(2)})
	},
	"agent_mcp": func(a args) (string, error) { // its MCP servers, or one asked to do something, as told: JSON
		return marshal(wire.Answer(wire.Request{Do: "mcp", Agent: a.at(0), What: a.at(1), Value: a.at(2)}))
	},
	"agent_cost": func(a args) (string, error) { // what its session cost, as told: JSON
		return marshal(wire.Answer(wire.Request{Do: "cost", Agent: a.at(0)}))
	},
	"agent_stop_jobs": func(a args) (string, error) { // its session, then what it runs, each asked whatever the others answer
		var errs []error
		for _, id := range a.list[min(1, len(a.list)):] {
			_, err := wire.Answer(wire.Request{Do: "stop-job", Agent: a.at(0), Value: id})
			if err == nil {
				agents.SubagentsGone(a.at(0), []string{id})
			}
			errs = append(errs, err)
		}
		return "", errors.Join(errs...)
	},
	"agent_options": func(a args) (string, error) { // as told: JSON
		return marshal(wire.Answer(wire.Request{Do: "options", Agent: a.at(0)}))
	},
	"agent_running": func(args) (string, error) { // the daemon's agents, as told: JSON
		return marshal(wire.Answer(wire.Request{Do: "list"}))
	},
	"agent_adopt": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "adopt", Agent: a.at(0)})
	},
	"agent_restart": func(a args) (string, error) {
		return "", wire.Do(wire.Request{Do: "restart", Agent: a.at(0)})
	},
	"agent_stop":        func(a args) (string, error) { return "", agents.Stop(a.at(0)) },
	"agent_free":        func(a args) (string, error) { return agents.Free(a.at(0)) },
	"agent_prompt_told": func(a args) (string, error) { return "", agents.PromptTold(a.at(0), a.at(1)) },
	"pr_agent":          func(a args) (string, error) { return agents.PRAgent(a.at(0)) },
	"pr_spawning_now": func(a args) (string, error) {
		if !agents.SpawningNow(a.at(0)) {
			return "", errors.New("no spawn under way")
		}
		return "", nil
	},
	"harness_do": func(a args) (string, error) {
		if len(a.list) < 2 {
			return "", errors.New("usage: harness_do <harness> <what> [args…]")
		}
		return agents.HarnessDo(a.at(0), a.at(1), a.list[2:]...)
	},
	// Neovim, kitty: the one to run, as JSON
	"nvim_at":  func(a args) (string, error) { return marshal(editor.Nvim(a.list)) },
	"kitty_at": func(a args) (string, error) { return marshal(editor.Kitty(a.at(0))) },
	// Settings
	"deck_set_setting": func(a args) (string, error) { return "", settings.Set(a.at(0), json.RawMessage(a.at(1))) },
}

// gh: a GitHub helper, given the client (gh's sign-in)
func gh(f func(c *github.Client, a args) (string, error)) func(a args) (string, error) {
	return func(a args) (string, error) {
		c, err := github.Default()
		if err != nil {
			return "", err
		}
		return f(c, a)
	}
}

// withSentry: a Sentry helper (fn), given the client of the view followed
func withSentry(fn string, f func(c *sentry.Client, a args) (string, error)) func(a args) (string, error) {
	return func(a args) (string, error) {
		c, err := sentry.New(fn)
		if err != nil {
			return "", err
		}
		return f(c, a)
	}
}

// args: a helper's arguments, as the shell had them
type args struct {
	ctx  context.Context
	list []string
}

// at: the i-th ("": none)
func (a args) at(i int) string {
	if i < len(a.list) {
		return a.list[i]
	}
	return ""
}

// number: the i-th, a number (0: none)
func (a args) number(i int) int {
	n, _ := strconv.Atoi(a.at(i))
	return n
}

// commas: the i-th, comma separated ("": none)
func (a args) commas(i int) []string {
	if a.at(i) == "" {
		return nil
	}
	return strings.Split(a.at(i), ",")
}

// nativeLimit: how long a helper takes at most. The organization's people
// are the slowest, up to 3 minutes.
const nativeLimit = 5 * time.Minute

// helper: what m.sh calls; none: it fails. Failing, its error says why, or
// what it printed (agent_free's words). Trailing line breaks trimmed.
func helper(fn string, list ...string) (string, error) {
	f, ok := native[fn]
	if !ok {
		return "", errors.New("deck: no such helper: " + fn)
	}
	ctx, cancel := context.WithTimeout(context.Background(), nativeLimit)
	defer cancel()
	out, err := f(args{ctx, list})
	if err != nil {
		err = errors.New(github.Why(err))
	}
	return strings.TrimRight(out, "\n"), err
}

func marshal(v any, err error) (string, error) {
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(v)
	return string(out), err
}
