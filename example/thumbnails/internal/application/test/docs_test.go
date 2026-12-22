package application_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	"github.com/yourorg/thumbnails/configs"
	"github.com/yourorg/thumbnails/internal/adapter/inbound/httpapi"
	"github.com/yourorg/thumbnails/internal/domain"
	"github.com/yourorg/thumbnails/internal/port/inbound/commands"
	"github.com/yourorg/thumbnails/internal/service"
)

// A placeholder such as <PNG 640x480> in a request is replaced by a generated
// image of that format and size; in a response it is checked by decoding the
// body.
func TestDocumentedHTTPExamples(t *testing.T) {
	cfg, err := configs.Load()
	if err != nil {
		t.Fatal(err)
	}
	thumbnails := service.NewThumbnailService(cfg.Work.MaxJobs, cfg.Work.MaxWait)
	srv := httpapi.NewServer(cfg.HTTP, config.Shutdown{Timeout: time.Second}, thumbnails)

	exchanges := doccheck.Exchanges(t, doccheck.Read(t, "README.md"))
	if len(exchanges) == 0 {
		t.Fatal("README.md shows no HTTP examples")
	}
	for _, e := range exchanges {
		if p, ok := doccheck.Placeholder(e.Body); ok {
			e.Body = string(generate(t, parsePicture(t, p)))
		}
		rec := doccheck.Replay(t, srv, e)
		if p, ok := doccheck.Placeholder(e.WantBody); ok {
			want := parsePicture(t, p)
			header, name, err := image.DecodeConfig(rec.Body)
			got := picture{format: strings.ToUpper(name), width: header.Width, height: header.Height}
			if err != nil || got != want {
				doccheck.Errorf(t, "%s: the service answered %v (%v), the README shows %v", e, got, err, want)
			}
		}
	}
}

// picture is what a placeholder stands for: <PNG 640x480>, or
// <PNG 640x480, truncated> for the first half of one.
type picture struct {
	format        string // PNG or JPEG
	width, height int
	truncated     bool
}

func (p picture) String() string { return fmt.Sprintf("<%s %dx%d>", p.format, p.width, p.height) }

var pictureText = regexp.MustCompile(`^(PNG|JPEG) (\d+)x(\d+)(, truncated)?$`)

func parsePicture(t *testing.T, s string) picture {
	t.Helper()
	m := pictureText.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("placeholder <%s>: want <PNG 640x480>, <JPEG 640x480> or <PNG 640x480, truncated>", s)
	}
	w, _ := strconv.Atoi(m[2])
	h, _ := strconv.Atoi(m[3])
	return picture{format: m[1], width: w, height: h, truncated: m[4] != ""}
}

func generate(t *testing.T, p picture) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, p.width, p.height))
	for y := range p.height {
		for x := range p.width {
			img.SetGray(x, y, color.Gray{Y: uint8((x + y) % 256)})
		}
	}
	var buf bytes.Buffer
	var err error
	if p.format == "PNG" {
		err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	if p.truncated {
		return buf.Bytes()[:buf.Len()/2]
	}
	return buf.Bytes()
}

func TestReasonsAreDocumented(t *testing.T) {
	want := map[string]bool{}
	for _, r := range doccheck.Reasons(t) {
		if r.Kind == errs.Internal {
			// Callers see an internal reason as a bare 500, so it belongs
			// in a table for operators, as in the orders example.
			doccheck.Errorf(t, "%s is an internal reason: document it for operators and extend this test", r.Name)
			continue
		}
		want[r.Name] = true
	}
	documented := map[string]bool{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Errors")) {
		documented[doccheck.Text(row["Reason"])] = true
	}
	for name := range want {
		if !documented[name] {
			doccheck.Errorf(t, "the code returns %s, which README.md § Errors does not list", name)
		}
	}
	for name := range documented {
		if !want[name] {
			doccheck.Errorf(t, "README.md § Errors lists %s, which the code does not return", name)
		}
	}
}

// limits are the contract limits of the domain, with the places in
// api/openapi.yaml that state them: a number, or a description that
// mentions it.
var limits = map[string]struct {
	value   int
	openAPI [][]string
}{
	"MaxEdge": {domain.MaxEdge, [][]string{
		{"components", "parameters", "Width", "schema", "maximum"},
		{"components", "parameters", "Height", "schema", "maximum"},
	}},
	"MaxPixels": {domain.MaxPixels, [][]string{
		{"paths", "/v1/thumbnails", "post", "requestBody", "description"},
	}},
}

// number matches a number, with commas between groups of thousands.
var number = regexp.MustCompile(`\d+(?:,\d{3})*`)

// numbers returns the numbers written in s, such as 16000000 for both
// "16000000" and "16,000,000".
func numbers(s string) []int {
	var out []int
	for _, n := range number.FindAllString(s, -1) {
		v, _ := strconv.Atoi(strings.ReplaceAll(n, ",", ""))
		out = append(out, v)
	}
	return out
}

func TestLimitsAreDocumented(t *testing.T) {
	for _, c := range doccheck.Consts(t, "internal/domain") {
		if _, ok := limits[c.Name]; strings.HasPrefix(c.Name, "Max") && !ok {
			t.Errorf("add domain.%s to limits in this test, to README.md § Limits and to api/openapi.yaml", c.Name)
		}
	}
	documentedValue := map[string]string{}
	for _, row := range doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "README.md"), "Limits")) {
		if name := doccheck.Text(row["Constant"]); name != "" {
			documentedValue[name] = row["Value"]
		}
	}
	var openAPI map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &openAPI)
	for name, limit := range limits {
		cell, ok := documentedValue[name]
		switch {
		case !ok:
			doccheck.Errorf(t, "README.md § Limits has no row for %s", name)
		case !slices.Contains(numbers(cell), limit.value):
			doccheck.Errorf(t, "README.md § Limits shows %q for %s, which is %d", cell, name, limit.value)
		}
		for _, path := range limit.openAPI {
			got := doccheck.Lookup(t, openAPI, path...)
			text, _ := got.(string)
			if got != any(limit.value) && !slices.Contains(numbers(text), limit.value) {
				doccheck.Errorf(
					t,
					"api/openapi.yaml %s says %v, domain.%s is %d",
					strings.Join(path, "."),
					got,
					name,
					limit.value,
				)
			}
		}
	}
}

func useCases() []string {
	var names []string
	for m := range reflect.TypeFor[commands.ThumbnailCommands]().Methods() {
		names = append(names, m.Name)
	}
	return names
}

func TestEveryUseCaseHasAFlow(t *testing.T) {
	flows := doccheck.Section(t, doccheck.Read(t, "README.md"), "Flow")
	for _, name := range useCases() {
		if !slices.Contains(doccheck.Headings(flows, 3), name) {
			doccheck.Errorf(t, "README.md § Flow has no section %q for the use case", name)
		}
	}
}

func TestUseCaseTableMatchesTheContracts(t *testing.T) {
	var openAPI map[string]any
	doccheck.YAML(t, "api/openapi.yaml", &openAPI)
	routes := map[string]bool{}
	paths, _ := doccheck.Lookup(t, openAPI, "paths").(map[string]any)
	for path, item := range paths {
		methods, _ := item.(map[string]any)
		for method := range methods {
			routes[strings.ToUpper(method)+" "+path] = true
		}
	}
	rows := useCaseTable(t)
	listed := map[string]bool{}
	for _, row := range rows {
		name := doccheck.Text(row["Use case"])
		listed[name] = true
		if len(doccheck.CodeSpans(row["HTTP"])) == 0 {
			doccheck.Errorf(t, "README.md § Use cases: %s has no entry point", name)
		}
	}
	for _, name := range useCases() {
		if !listed[name] {
			doccheck.Errorf(t, "README.md § Use cases does not list %s", name)
		}
		delete(listed, name)
	}
	for name := range listed {
		doccheck.Errorf(t, "README.md § Use cases lists %s, which commands.ThumbnailCommands does not have", name)
	}
	for route, useCase := range doccheck.Bindings(t, rows, "HTTP") {
		if !routes[route] {
			doccheck.Errorf(
				t,
				"README.md § Use cases binds %s to %s, but api/openapi.yaml does not declare it",
				route,
				useCase,
			)
		}
	}
}

func useCaseTable(t *testing.T) []map[string]string {
	t.Helper()
	return doccheck.Table(
		t,
		doccheck.Section(t, doccheck.Read(t, "README.md"), "Use cases from entry point to outcome"),
	)
}

func TestFlowsShowTheirOwnUseCase(t *testing.T) {
	page := doccheck.FlowPage{
		Name:           "README.md § Flow",
		Text:           doccheck.Section(t, doccheck.Read(t, "README.md"), "Flow"),
		UseCaseByRoute: doccheck.Bindings(t, useCaseTable(t), "HTTP"),
		KnownNames:     doccheck.Names(t, configs.Config{}),
	}
	for _, name := range useCases() {
		if slices.Contains(doccheck.Headings(page.Text, 3), name) { // else TestEveryUseCaseHasAFlow reports it
			doccheck.Flow(t, page, name)
		}
	}
}

func TestNamedFilesAndTestsExist(t *testing.T) {
	doccheck.GoFiles(t)
	doccheck.TestNames(t)
}

func TestLintRulesCoverTheService(t *testing.T) {
	doccheck.LintCoversService(t)
}
