package configs_test

import (
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/yourorg/orders/configs"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
)

func TestLoadReportsEveryProblemByName(t *testing.T) {
	t.Setenv("DB_URL", "")
	t.Setenv("AUTH_ISSUER", "")
	t.Setenv("DB_LOCK_TIMEOUT", "6s")               // not below the 5s statement timeout
	t.Setenv("GRPC_MAX_CONNECTION_AGE_GRACE", "1s") // shorter than the 10s call timeout
	_, err := configs.Load()
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"DB_URL is required", "AUTH_ISSUER", "DB_LOCK_TIMEOUT must be shorter", "GRPC_MAX_CONNECTION_AGE_GRACE",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	t.Setenv("DB_URL", "postgres://app:hunter2@localhost/orders")
	t.Setenv("AUTH_ISSUER", "https://issuer.example")
	t.Setenv("AUTH_AUDIENCE", "orders")
	t.Setenv("AUTH_JWKS_URL", "https://issuer.example/jwks.json")
	c, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.GRPC.Addr != ":50051" || c.DB.LockTimeout >= c.DB.StatementTimeout ||
		c.DB.StatementTimeout >= c.GRPC.CallTimeout ||
		c.GRPC.MaxStreamsPerConn == 0 || c.GRPC.MaxConnectionAge == 0 ||
		c.GRPC.MaxConnectionAgeGrace < c.GRPC.CallTimeout {
		t.Fatalf("bad defaults: %+v", c)
	}
	if strings.Contains(fmt.Sprintf("%+v", c), "hunter2") {
		t.Fatal("formatting the config leaks the database password")
	}
}

var requiredForTest = map[string]string{
	"AUTH_ISSUER":   "https://issuer.example.com/",
	"AUTH_AUDIENCE": "orders",
	"AUTH_JWKS_URL": "https://issuer.example.com/.well-known/jwks.json",
	"DB_URL":        "postgres://orders@localhost/orders",
}

func TestConfigurationTableMatchesTheCode(t *testing.T) {
	fields := envFields(reflect.TypeFor[configs.Config]())
	for name := range fields {
		t.Setenv(name, "") // empty counts as unset: start from the defaults
	}
	for name, value := range requiredForTest {
		t.Setenv(name, value)
	}
	defaults, err := configs.Load()
	if err != nil {
		t.Fatalf("Load with only the required variables set: %v", err)
	}

	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/operations.md"), "Configuration"))
	documented := map[string]bool{}
	for _, row := range rows {
		name, def := doccheck.Text(row["Variable"]), row["Default"]
		documented[name] = true
		field, ok := fields[name]
		if !ok {
			doccheck.Errorf(t, "%s is documented, but Config does not read it", name)
			continue
		}
		if secret := field.Type == reflect.TypeFor[config.Secret](); secret != strings.Contains(def, "secret") {
			doccheck.Errorf(t, "%s: the code holds it as a secret: %v; the documentation: %v", name, secret, !secret)
		}
		_, inTest := requiredForTest[name]
		if required := strings.HasPrefix(def, "required"); required != inTest {
			doccheck.Errorf(t, "%s: documented as required: %v; in requiredForTest: %v", name, required, inTest)
			continue
		}
		if inTest {
			t.Setenv(name, "")
			if _, err := configs.Load(); err == nil || !strings.Contains(err.Error(), name) {
				doccheck.Errorf(t, "%s is documented as required, but Load does not fail without it", name)
			}
			t.Setenv(name, requiredForTest[name])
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
			doccheck.Errorf(t, "%s is read by Config but not documented in docs/operations.md § Configuration", name)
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
