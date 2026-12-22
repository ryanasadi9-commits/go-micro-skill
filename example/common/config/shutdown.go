package config

import "time"

// Shutdown budgets a drain. DrainDelay + Timeout must fit inside the
// platform's termination grace period (Kubernetes:
// terminationGracePeriodSeconds, 30s by default), or the process is killed
// mid-drain.
type Shutdown struct {
	DrainDelay time.Duration `env:"SHUTDOWN_DRAIN_DELAY"`
	Timeout    time.Duration `env:"SHUTDOWN_TIMEOUT"`
}
