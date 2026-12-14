package render

import (
	"fmt"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"

	"github.com/heimdall-dev/heimdall/internal/config"
)

// ResetJobs reuses the reviewed pod security and credential builders. The
// monotonic nonce distinguishes separate resets without changing deployment
// generation. An interrupted attempt is re-created from a clean baseline.
func ResetJobs(cfg *config.Config, ctx Context, nonce int64) ([]Object, []Object, error) {
	if nonce < 1 {
		return nil, nil, fmt.Errorf("reset nonce must be positive")
	}
	p, err := Render(cfg, ctx)
	if err != nil {
		return nil, nil, err
	}
	b := &builder{cfg: cfg, ctx: ctx, platform: ctx.Platform.withDefaults(), ns: p.Namespace}
	var database []Object
	if pg := cfg.Dependencies.Postgres; pg != nil {
		job := b.dbAdminJob("reset", pg, nil, `psql -v ON_ERROR_STOP=1 -f `+scriptsDir+`/clone.sql`)
		job.Name = generationName(ctx.Generation, "heimdall-reset", fmt.Sprint(nonce))
		// Reset never unfreezes or re-runs migrations against the baseline.
		markResetJob(job, nonce)
		database = append(database, job)
	}
	var smoke []Object
	stage, _ := p.Stage(StageSmoke)
	for _, step := range stage.Steps {
		for _, o := range step.Objects {
			j := o.(*batchv1.Job).DeepCopy()
			j.Name = generationName(ctx.Generation, "heimdall-reset-smoke", fmt.Sprint(nonce), j.Spec.Template.Labels["app.kubernetes.io/name"])
			markResetJob(j, nonce)
			smoke = append(smoke, j)
		}
	}
	return database, smoke, nil
}

const LabelResetNonce = "heimdall.dev/reset-nonce"

func markResetJob(j *batchv1.Job, nonce int64) {
	j.Labels[LabelResetNonce] = fmt.Sprint(nonce)
	j.Spec.Template.Labels[LabelResetNonce] = fmt.Sprint(nonce)
}

// QAJobs renders only commands declared in the validated deployment, never
// command text from the caller. The app role can only reach the working DB.
type QAJobs struct {
	Check, Prepare, Verify []Object
}

func ResetQAJobs(cfg *config.Config, ctx Context, nonce int64, name string) (QAJobs, error) {
	var out QAJobs
	if nonce < 1 {
		return out, fmt.Errorf("reset nonce must be positive")
	}
	q, found := cfg.Scenario(name)
	if name != "" && !found {
		return out, fmt.Errorf("scenario is not declared")
	}
	p, err := Render(cfg, ctx)
	if err != nil {
		return out, err
	}
	b := &builder{cfg: cfg, ctx: ctx, platform: ctx.Platform.withDefaults(), ns: p.Namespace}
	b.resolveImages()
	b.resolveURLs()
	if check := cfg.ResetCheck; check != nil {
		out.Check = []Object{b.qaJob(nonce, "baseline-check", check.Service, check.Command, check.Timeout)}
	}
	if found {
		if q.Prepare != "" {
			out.Prepare = []Object{b.qaJob(nonce, "scenario-prepare", q.Service, q.Prepare, q.Timeout)}
		}
		out.Verify = []Object{b.qaJob(nonce, "scenario-verify", q.Service, q.Verify, q.Timeout)}
	}
	return out, b.errs.err()
}

func (b *builder) qaJob(nonce int64, phase, service, command string, timeout config.Duration) *batchv1.Job {
	c := container("qa", b.images[service], !b.platform.WritableRootFilesystem)
	c.Command = []string{"sh", "-c", command}
	// Deliberately omit application secrets, user env and admin credentials.
	c.Env = b.workloadEnv("qa", 0, nil, nil, liveDatabase)
	c.Resources = b.workloadResources("services."+service, b.cfg.Services[service].Resources)
	c.VolumeMounts = []corev1.VolumeMount{mount("tmp", "/tmp")}
	spec := b.podSpec(appUID, appGID, corev1.RestartPolicyNever, []corev1.Volume{scratch("tmp", tmpSize)}, c)
	job := b.job(generationName(b.ctx.Generation, "heimdall-reset", phase, fmt.Sprint(nonce)), "heimdall-"+phase, "qa", StageSmoke, timeout.Std(), 0, spec)
	markResetJob(job, nonce)
	return job
}
