package configs_test

import (
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yourorg/thumbnails/configs"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
)

func TestLoadAppliesDefaults(t *testing.T) {
	c, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTP.Addr != ":8080" || c.Work.MaxJobs < 1 || c.Work.MaxWait >= c.HTTP.RequestTimeout ||
		c.HTTP.RequestTimeout >= c.HTTP.WriteTimeout || c.Shutdown.Timeout < c.HTTP.RequestTimeout {
		t.Fatalf("bad defaults: %+v", c)
	}
	if c.Shutdown.DrainDelay+c.Shutdown.Timeout >= 30*time.Second {
		t.Fatal("the default drain does not fit Kubernetes' default 30s grace period")
	}
}

func TestLoadReportsEveryProblemByName(t *testing.T) {
	t.Setenv("WORK_MAX_JOBS", "-1")
	t.Setenv("WORK_MAX_WAIT", "1m")     // not below the 15s request timeout
	t.Setenv("SHUTDOWN_TIMEOUT", "10s") // shorter than a request may take
	_, err := configs.Load()
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"WORK_MAX_JOBS", "WORK_MAX_WAIT", "SHUTDOWN_TIMEOUT"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestConfigurationTableMatchesTheCode(t *testing.T) {
	fields := envFields(reflect.TypeFor[configs.Config]())
	for name := range fields {
		t.Setenv(name, "") // empty counts as unset: start from the defaults
	}
	defaults, err := configs.Load()
	if err != nil {
		t.Fatalf("Load with no variables set: %v", err)
	}

	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Configuration"))
	documented := map[string]bool{}
	for _, row := range rows {
		name, def := doccheck.Text(row["Variable"]), row["Default"]
		documented[name] = true
		field, ok := fields[name]
		if !ok {
			doccheck.Errorf(t, "%s is documented, but Config does not read it", name)
			continue
		}
		if field.Type == reflect.TypeFor[config.Secret]() || strings.Contains(def, "required") ||
			strings.Contains(def, "secret") {
			doccheck.Errorf(
				t,
				"%s: this test assumes no setting is required or secret; extend it as in the orders example",
				name,
			)
			continue
		}
		values := doccheck.CodeSpans(def)
		if len(values) != 1 {
			continue // a computed default, described in words
		}
		t.Setenv(name, values[0])
		got, err := configs.Load()
		t.Setenv(name, "")
		if err != nil || !reflect.DeepEqual(got, defaults) {
			doccheck.Errorf(
				t,
				"%s: the documented default %s is not what Load applies (error: %v)",
				name,
				values[0],
				err,
			)
		}
	}
	for name := range fields {
		if !documented[name] {
			doccheck.Errorf(t, "%s is read by Config but not documented in README.md § Configuration", name)
		}
	}
}

func envFields(t reflect.Type) map[string]reflect.StructField {
	fields := map[string]reflect.StructField{}
	for f := range t.Fields() {
		if name, ok := f.Tag.Lookup("env"); ok {
			fields[name] = f
		} else if f.Type.Kind() == reflect.Struct {
			maps.Copy(fields, envFields(f.Type))
		}
	}
	return fields
}
