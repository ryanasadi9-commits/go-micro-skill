package configs

import (
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/yourorg/common/config"
)

type Config struct {
	HTTP     HTTP
	Work     Work
	Shutdown Shutdown
}

type HTTP struct {
	Addr              string        `env:"HTTP_ADDR"`
	RequestTimeout    time.Duration `env:"HTTP_REQUEST_TIMEOUT"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT"`
	MaxHeaderBytes    int           `env:"HTTP_MAX_HEADER_BYTES"`
	MaxBodyBytes      int64         `env:"HTTP_MAX_BODY_BYTES"`
}

// Work bounds the thumbnail jobs. A job holds its upload, the decoded image
// (up to 8 bytes per pixel, so 128 MB at domain.MaxPixels) and the
// thumbnail: MaxJobs of them must fit in the memory limit, and more jobs
// than CPUs only make each one slower.
type Work struct {
	MaxJobs int           `env:"WORK_MAX_JOBS"`
	MaxWait time.Duration `env:"WORK_MAX_WAIT"` // for a free job slot, then 503 BUSY
}

// Shutdown budgets. DrainDelay + Timeout must fit inside the platform's
// termination grace period (Kubernetes: terminationGracePeriodSeconds,
// 30s by default), or the process is killed mid-drain.
type Shutdown struct {
	DrainDelay time.Duration `env:"SHUTDOWN_DRAIN_DELAY"`
	Timeout    time.Duration `env:"SHUTDOWN_TIMEOUT"`
}

// Load returns errors that name settings, never their values.
func Load() (Config, error) {
	var c Config
	if err := config.Load(&c, config.Env()); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	setDefault(&c.HTTP.Addr, ":8080")
	setDefault(&c.HTTP.RequestTimeout, 15*time.Second) // uploads take time
	setDefault(&c.HTTP.ReadHeaderTimeout, 5*time.Second)
	setDefault(&c.HTTP.ReadTimeout, 15*time.Second)
	setDefault(&c.HTTP.WriteTimeout, 20*time.Second)
	setDefault(&c.HTTP.IdleTimeout, 60*time.Second)
	setDefault(&c.HTTP.MaxHeaderBytes, 16<<10)
	setDefault(&c.HTTP.MaxBodyBytes, 8<<20)
	setDefault(&c.Work.MaxJobs, runtime.GOMAXPROCS(0)) // the container's CPU limit
	setDefault(&c.Work.MaxWait, 2*time.Second)
	setDefault(&c.Shutdown.DrainDelay, 5*time.Second)
	setDefault(&c.Shutdown.Timeout, 20*time.Second)
	if err := c.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return c, nil
}

func setDefault[T comparable](field *T, value T) {
	var zero T
	if *field == zero {
		*field = value
	}
}

func (c Config) validate() error {
	var problems []error
	check := func(ok bool, msg string) {
		if !ok {
			problems = append(problems, errors.New(msg))
		}
	}
	check(c.HTTP.RequestTimeout < c.HTTP.WriteTimeout,
		"HTTP_REQUEST_TIMEOUT must be shorter than HTTP_WRITE_TIMEOUT, so error responses can still be written")
	check(c.HTTP.ReadHeaderTimeout > 0 && c.HTTP.ReadTimeout > 0 && c.HTTP.IdleTimeout > 0,
		"HTTP read and idle timeouts must be positive")
	check(c.HTTP.MaxHeaderBytes > 0 && c.HTTP.MaxBodyBytes > 0, "HTTP size limits must be positive")
	check(c.Work.MaxJobs > 0, "WORK_MAX_JOBS must be positive")
	check(c.Work.MaxWait > 0 && c.Work.MaxWait < c.HTTP.RequestTimeout,
		"WORK_MAX_WAIT must be positive and shorter than HTTP_REQUEST_TIMEOUT, so a busy service answers before the deadline")
	check(c.Shutdown.DrainDelay >= 0 && c.Shutdown.Timeout >= c.HTTP.RequestTimeout,
		"SHUTDOWN_DRAIN_DELAY must not be negative and SHUTDOWN_TIMEOUT must be at least HTTP_REQUEST_TIMEOUT, so requests in flight can finish")
	return errors.Join(problems...)
}
