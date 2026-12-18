package orchestrator

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/githubapp"
)

// DispatchOutbox delivers only committed state. The row lock prevents an old
// HTTP response arriving after a newer generation's comment/check update.
func (s *Service) DispatchOutbox(ctx context.Context) error {
	tenants, err := s.o.Store.ActiveTenants(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, tenant := range tenants {
		p := principal(tenant, "github:outbox")
		// Claim immediately before processing. Leasing a large batch and then
		// doing serial network calls can let the later leases expire unseen.
		items, err := s.o.Store.ClaimOutbox(ctx, p, 1)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		for _, item := range items {
			job, cancel := context.WithTimeout(ctx, s.o.DeliveryTimeout)
			err = s.deliver(job, p, item)
			cancel()
			if err != nil {
				delay := time.Second * time.Duration(1<<min(item.Attempts, 8))
				j, _ := rand.Int(rand.Reader, big.NewInt(500))
				delay += time.Duration(j.Int64()) * time.Millisecond
				var apiErr *githubapp.APIError
				if errors.As(err, &apiErr) && apiErr.RetryAfter > delay {
					delay = apiErr.RetryAfter
				}
				if delay > time.Hour {
					delay = time.Hour
				}
				if retryErr := s.o.Store.RetryOutbox(ctx, p, item.ID, item.LeaseToken, delay, "GitHub delivery failed"); retryErr != nil {
					failures = append(failures, retryErr)
				}
			}
		}
	}
	return errors.Join(failures...)
}

func (s *Service) recoverComment(ctx context.Context, repo domain.Repository, number int64, marker string, id int64) (int64, error) {
	bot, err := s.o.GitHub.BotLogin(ctx)
	if err != nil {
		return 0, err
	}
	if id > 0 {
		comment, err := s.o.GitHub.Comment(ctx, ref(repo), id)
		if err == nil && comment.User.Login == bot && strings.Contains(comment.Body, marker) {
			return id, nil
		}
		if err != nil && !errors.Is(err, githubapp.ErrNotFound) {
			return 0, err
		}
	}
	comments, err := s.o.GitHub.ListComments(ctx, ref(repo), number)
	if err != nil {
		return 0, err
	}
	for _, c := range comments {
		if c.User.Login == bot && strings.Contains(c.Body, marker) {
			return c.ID, nil
		}
	}
	return 0, nil
}

// A retry may have lost the response to a successful create. Match both the
// external identity and the App on this exact commit before editing a check.
func (s *Service) writeCheck(ctx context.Context, repo domain.Repository, check githubapp.CheckUpdate) (int64, error) {
	checks, err := s.o.GitHub.Checks(ctx, ref(repo), check.HeadSHA)
	if err != nil {
		return 0, err
	}
	var id int64
	for _, existing := range checks {
		if existing.ExternalID == check.ExternalID && s.o.GitHub.OwnCheck(existing) {
			id = existing.ID
			break
		}
	}
	return s.o.GitHub.WriteCheck(ctx, ref(repo), id, check)
}

func refusal(pr domain.PullRequest) string {
	if pr.Fork {
		return "Heimdall Preview: fork pull requests are disabled."
	}
	return "Heimdall Preview: configuration refused for `" + pr.HeadSHA + "`. Check heimdall.yaml with `heimdall validate` and review the tenant policy and default-branch baseline."
}

func (s *Service) deliver(ctx context.Context, p domain.Principal, item domain.Outbox) error {
	if item.Kind == "github.notice" || item.Kind == "github.command" {
		var payload struct {
			RepositoryID string `json:"repositoryID"`
			PullRequest  int64  `json:"pullRequest"`
			DeliveryID   string `json:"deliveryID"`
			Body         string `json:"body"`
		}
		if json.Unmarshal(item.Payload, &payload) != nil || payload.RepositoryID == "" || payload.PullRequest < 1 || len(payload.Body) > 16384 {
			return errors.New("invalid GitHub message outbox")
		}
		if item.Kind == "github.notice" {
			err := s.o.Store.WithGitHubNotice(ctx, p, payload.RepositoryID, payload.PullRequest, func(repo domain.Repository, pr domain.PullRequest, e *domain.Environment) error {
				body := "Heimdall Preview: waiting for a trusted CI build."
				switch {
				case pr.Fork || pr.State == "refused":
					body = refusal(pr)
				case pr.NeedsApproval && pr.ApprovedSHA != pr.HeadSHA:
					body = "Heimdall Preview: a maintainer must review this exact commit and comment `/heimdall approve " + pr.HeadSHA + "`."
				case e != nil:
					body, _ = Presentation(repo, *e)
				case pr.State == "closed":
					body = "Heimdall Preview: this pull request is closed."
				}
				marker := noticeMarker(repo, payload.PullRequest)
				id, err := s.recoverComment(ctx, repo, payload.PullRequest, marker, 0)
				if err != nil {
					return err
				}
				_, err = s.o.GitHub.WriteComment(ctx, ref(repo), payload.PullRequest, id, marker+"\n\n"+body)
				if err == nil && pr.State == "refused" && !pr.Fork {
					check := githubapp.CheckUpdate{
						Name: "Heimdall Preview", HeadSHA: pr.HeadSHA, Status: "completed", Conclusion: "failure",
						ExternalID: fmt.Sprintf("heimdall:refused:%d:%d:%s", repo.GitHubID, pr.Number, pr.HeadSHA),
					}
					check.Output.Title = "Heimdall Preview: configuration refused"
					check.Output.Summary = body
					_, err = s.writeCheck(ctx, repo, check)
				}
				return err
			})
			if err != nil {
				return err
			}
			return s.o.Store.FinishOutbox(ctx, p, item.ID, item.LeaseToken, item.Generation, domain.GitHubDelivery{})
		}
		repo, err := s.o.Store.GetRepository(ctx, p, payload.RepositoryID)
		if err != nil {
			return err
		}
		marker := noticeMarker(repo, payload.PullRequest)
		if item.Kind == "github.command" {
			marker = "<!-- heimdall-command:v1:" + payload.DeliveryID + " -->"
		}
		id, err := s.recoverComment(ctx, repo, payload.PullRequest, marker, 0)
		if err != nil {
			return err
		}
		if _, err = s.o.GitHub.WriteComment(ctx, ref(repo), payload.PullRequest, id, marker+"\n\nHeimdall: "+payload.Body); err != nil {
			return err
		}
		return s.o.Store.FinishOutbox(ctx, p, item.ID, item.LeaseToken, item.Generation, domain.GitHubDelivery{})
	}
	if item.Kind != "github.preview" {
		return errors.New("unsupported outbox kind")
	}
	var delivered domain.GitHubDelivery
	err := s.o.Store.WithGitHubDelivery(ctx, p, item.EnvironmentID, func(e domain.Environment, d domain.GitHubDelivery) (domain.GitHubDelivery, error) {
		// Stale rows are discarded before any HTTP write. A later row will
		// deliver current state, including runtime updates in this generation.
		if e.Generation != item.Generation {
			return d, domain.ErrStaleGeneration
		}
		repo, err := s.o.Store.GetRepository(ctx, p, e.RepositoryID)
		if err != nil {
			return d, err
		}
		marker := noticeMarker(repo, e.PullRequest)
		commentID, err := s.recoverComment(ctx, repo, e.PullRequest, marker, d.CommentID)
		if err != nil {
			return d, err
		}
		body, check := Presentation(repo, e)
		if e.BuildState == "pending" || e.DesiredState == "Destroyed" {
			pr, err := s.o.Store.GetPullRequest(ctx, p, repo.ID, e.PullRequest)
			if err != nil && (e.DesiredState != "Destroyed" || !errors.Is(err, domain.ErrNotFound)) {
				return d, err
			}
			if pr.State == "refused" || pr.Fork {
				// A previous deployment may finish cleanup after the current
				// head is refused. Its neutral check belongs to the old head.
				body = refusal(pr)
			} else if e.DesiredState == "Running" && pr.NeedsApproval && pr.HeadSHA == e.Commit && pr.ApprovedSHA != e.Commit {
				// The normal status row can arrive after the onboarding notice.
				// Keep the actionable command on the single edited comment.
				body += "\nReview this commit, then have a maintainer comment `/heimdall approve " + e.Commit + "` before deploying.\n"
				check.Output.Title = "Heimdall Preview: approval required"
				check.Output.Summary = body
			}
		}
		commentID, err = s.o.GitHub.WriteComment(ctx, ref(repo), e.PullRequest, commentID, marker+"\n\n"+body)
		if err != nil {
			return d, err
		}
		// Each deployment has a check on its own commit. Never PATCH a prior
		// commit's check with a new generation's result.
		checkID, err := s.writeCheck(ctx, repo, check)
		if err != nil {
			return d, err
		}
		delivered = domain.GitHubDelivery{EnvironmentID: e.ID, Generation: e.Generation, CommentID: commentID, CheckID: checkID}
		return delivered, nil
	})
	if errors.Is(err, domain.ErrStaleGeneration) {
		return s.o.Store.FinishOutbox(ctx, p, item.ID, item.LeaseToken, item.Generation, domain.GitHubDelivery{})
	}
	if err != nil {
		return err
	}
	return s.o.Store.FinishOutbox(ctx, p, item.ID, item.LeaseToken, item.Generation, delivered)
}

// Presentation deliberately exposes bounded summaries, never logs, raw
// configuration, commands, secrets or stack traces.
func Presentation(repo domain.Repository, e domain.Environment) (string, githubapp.CheckUpdate) {
	state := e.Phase
	if e.BuildState == "pending" {
		state = "Waiting for trusted CI build"
	}
	if e.BuildState == "refused" {
		state = "Preview refused"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Heimdall Preview\n\n%s · generation %d · commit `%s`\n\n", state, e.Generation, e.Commit)
	if spec := e.ResetSpec(); e.ResetNonce > 0 && !spec.Resume && spec.DeploymentGeneration < e.Generation && e.DesiredState == "Running" && e.BuildState == "ready" {
		fmt.Fprintf(&b, "Reset #%d · baseline generation %d", e.ResetNonce, spec.DeploymentGeneration)
		if config.ValidScenarioName(spec.Scenario) {
			fmt.Fprintf(&b, " · QA scenario `%s`", spec.Scenario)
		}
		b.WriteString("\n\n")
	}
	if e.DesiredState == "Destroyed" {
		b.WriteString("Preview cleanup is complete when the status is Destroyed.\n\n")
	} else if e.ExpiryWarnedFor != nil && e.ExpiryWarnedFor.Equal(e.ExpiresAt) {
		b.WriteString("**Expiry warning** · This preview is scheduled for automatic cleanup within four hours. A maintainer can use `/heimdall extend 2h`.\n\n")
	}
	type endpoint struct {
		Service string `json:"service"`
		URL     string `json:"url"`
		Primary bool   `json:"primary"`
	}
	var status struct {
		URLs      []endpoint                                   `json:"urls"`
		Diagnoses []struct{ Code, Summary, Suggestion string } `json:"diagnoses"`
	}
	var detailsURL string
	if json.Unmarshal(e.Status, &status) == nil && e.Phase == "Ready" && e.BuildState == "ready" && e.DesiredState == "Running" {
		slices.SortFunc(status.URLs, func(a, b endpoint) int {
			return strings.Compare(a.Service, b.Service)
		})
		for _, entry := range status.URLs {
			u, err := url.Parse(entry.URL)
			if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.User == nil && u.Hostname() != "" && u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(entry.Service, "[]\n\r") {
				fmt.Fprintf(&b, "- %s: <%s>\n", entry.Service, u.String())
				if detailsURL == "" || entry.Primary {
					detailsURL = u.String()
				}
			}
		}
	}
	for i, d := range status.Diagnoses {
		if i >= 5 {
			break
		}
		if safePublicCode(d.Code) {
			fmt.Fprintf(&b, "- Diagnosis: `%s`. See the environment timeline for its redacted details.\n", d.Code)
		}
	}
	switch {
	case e.DesiredState == "Sleeping":
		b.WriteString("Managed data stays online and continues to incur costs. ")
		if e.Phase == "Suspending" {
			b.WriteString("Wait for sleep to finish before waking this preview.\n")
		} else {
			b.WriteString("Use `/heimdall wake` to resume the app before expiry.\n")
		}
	case e.Phase == "Waking":
		b.WriteString("Restoring application replicas. Links return after readiness checks.\n")
	case e.DesiredState == "Running" && e.Phase == "Failed" && e.ResetSpec().Resume:
		b.WriteString("Resolve the wake failure and use `/heimdall wake` again. The same deployment and data will be used.\n")
	case e.DesiredState == "Running" && e.BuildState == "ready":
		if e.Phase == "Ready" {
			b.WriteString("Maintainers can pause the app with `/heimdall sleep`.\n")
		}
		b.WriteString("Deployment commands include `/heimdall reset`, `/heimdall scenario NAME` and `/heimdall retry`.\n")
	}
	fmt.Fprintf(&b, "\nExpires: %s\n", e.ExpiresAt.UTC().Format(time.RFC3339))
	if e.DesiredState != "Destroyed" {
		b.WriteString("Maintainers can use `/heimdall extend 2h` or `/heimdall delete`.\n")
	}
	u := githubapp.CheckUpdate{Name: "Heimdall Preview", HeadSHA: e.Commit, ExternalID: checkExternal(e), DetailsURL: detailsURL, Status: "in_progress"}
	u.Output.Title = "Heimdall Preview: " + state
	u.Output.Summary = b.String()
	switch {
	case e.Phase == "Ready" && e.BuildState == "ready":
		u.Status = "completed"
		u.Conclusion = "success"
	case e.Phase == "Failed" || e.BuildState == "refused":
		u.Status = "completed"
		u.Conclusion = "failure"
	case e.Phase == "Destroyed" || e.Phase == "Sleeping":
		u.Status = "completed"
		u.Conclusion = "neutral"
	}
	return b.String(), u
}
func safePublicCode(s string) bool {
	if len(s) > 64 || s == "" {
		return false
	}
	for _, c := range s {
		allowed := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '.'
		if !allowed {
			return false
		}
	}
	return true
}
