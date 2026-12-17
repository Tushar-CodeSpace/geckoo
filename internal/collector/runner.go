package collector

import (
	"context"
	"fmt"
	"sync"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

// Runner executes local host and remote agentless checks concurrently.
type Runner struct {
	cfg     config.Config
	sshPool *SSHPool
}

// NewRunner creates a Runner for the provided configuration.
func NewRunner(cfg config.Config) *Runner {
	return &Runner{
		cfg:     cfg,
		sshPool: NewSSHPool(),
	}
}

// Close releases persistent collector resources such as cached SSH connections.
func (r *Runner) Close() error {
	if r == nil || r.sshPool == nil {
		return nil
	}
	return r.sshPool.Close()
}

// CheckJob represents an executable check target for independent realtime loops.
type CheckJob struct {
	Index int
	Name  string
	Run   func(context.Context) CheckResult
}

// Jobs returns all enabled host and target checks in configuration order.
func (r *Runner) Jobs() []CheckJob {
	var jobs []CheckJob
	if r.cfg.Host.IsEnabled() {
		hostCfg := r.cfg.Host
		jobs = append(jobs, CheckJob{
			Index: len(jobs),
			Name:  hostCfg.Name,
			Run: func(context.Context) CheckResult {
				return CheckHost(hostCfg)
			},
		})
	}

	for _, target := range r.cfg.Targets {
		if !target.IsEnabled() {
			continue
		}
		t := target
		jobs = append(jobs, CheckJob{
			Index: len(jobs),
			Name:  t.Name,
			Run: func(ctx context.Context) CheckResult {
				if t.Type == config.TargetSSH {
					return r.sshPool.Check(ctx, t)
				}
				return CheckTarget(ctx, t)
			},
		})
	}
	return jobs
}

// RunAll executes all enabled checks and returns results in config order.
func (r *Runner) RunAll(ctx context.Context) []CheckResult {
	jobs := r.Jobs()
	results := make([]CheckResult, len(jobs))
	concurrency := r.cfg.MaxConcurrency
	if concurrency <= 0 {
		concurrency = 16
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for _, j := range jobs {
		wg.Add(1)
		go func(j CheckJob) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[j.Index] = j.Run(ctx)
		}(j)
	}

	wg.Wait()
	return results
}

// CheckTarget dispatches a single TargetConfig to its protocol collector.
func CheckTarget(ctx context.Context, target config.TargetConfig) CheckResult {
	switch target.Type {
	case config.TargetSSH:
		return CheckSSH(ctx, target)
	case config.TargetHTTP:
		return CheckHTTP(ctx, target)
	case config.TargetTCP:
		return CheckTCP(ctx, target)
	case config.TargetICMP:
		return CheckICMP(ctx, target)
	case config.TargetSNMP:
		return CheckSNMP(ctx, target)
	default:
		res := newResult(target.Name, string(target.Type), "", target.Tags)
		res.Status = StatusDown
		res.Error = fmt.Sprintf("unsupported target type %q", target.Type)
		res.Summary = res.Error
		return res
	}
}
