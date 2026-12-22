package configs_test

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/yourorg/notifications/configs"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
)

var requiredForTest = map[string]string{
	"NATS_URL":      "nats://127.0.0.1:4222",
	"MAIL_BASE_URL": "https://mail.example.com",
	"MAIL_API_KEY":  "key",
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
			continue // no default, or a computed one, described in words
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

func TestChannelsAreTheDefaultSubjects(t *testing.T) {
	for name, value := range requiredForTest {
		t.Setenv(name, value)
	}
	c, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	doccheck.YAML(t, "api/asyncapi.yaml", &doc)
	for channel, subject := range map[string]string{
		"notificationsRequested": c.Consumer.Subject,
		"notificationsDead":      c.Consumer.DeadSubject,
	} {
		if got := doccheck.Lookup(t, doc, "channels", channel, "address"); got != subject {
			doccheck.Errorf(t, "api/asyncapi.yaml channel %s is %v, the default subject is %s", channel, got, subject)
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
