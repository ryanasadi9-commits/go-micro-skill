package doccheck

import (
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/yourorg/common/errs"
)

type Reason struct {
	Name string
	Kind errs.Kind
	Dir  string // the package that declares or returns it, such as "internal/domain"
}

var errsPath = reflect.TypeFor[errs.Error]().PkgPath()

var kindByName = map[string]errs.Kind{
	"Internal":           errs.Internal,
	"Invalid":            errs.Invalid,
	"NotFound":           errs.NotFound,
	"FailedPrecondition": errs.FailedPrecondition,
	"Conflict":           errs.Conflict,
	"AlreadyExists":      errs.AlreadyExists,
	"Unavailable":        errs.Unavailable,
	"ResourceExhausted":  errs.ResourceExhausted,
}

var classificationByName = map[string]*errs.Error{
	"ErrUnavailable": errs.ErrUnavailable,
	"ErrConflict":    errs.ErrConflict,
}

// Reasons returns every reason that the module's non-test code declares
// with errs.New, and every classification of package errs, such as
// errs.ErrUnavailable, that it uses, including those of the packages it
// imports from locally replaced modules. The kind and the reason of an errs.New
// call must be written out, as in errs.New(errs.Invalid, "INVALID_SKU", ...):
// a reason built at run time cannot be checked, so it fails the test.
func Reasons(t testing.TB) []Reason {
	t.Helper()
	var out []Reason
	for dir, file := range handWrittenGoFiles(t, Root(t)) {
		out = appendReasons(t, out, dir, file)
	}
	for _, shared := range sharedPackages(t) {
		for file, dir := range packageFiles(t, shared) {
			out = appendReasons(t, out, dir, file)
		}
	}
	slices.SortFunc(
		out,
		func(a, b Reason) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Dir, b.Dir)) },
	)
	return slices.Compact(out)
}

func appendReasons(t testing.TB, out []Reason, dir string, file *ast.File) []Reason {
	t.Helper()
	name, ok := importName(file, errsPath)
	if !ok {
		return out
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if isSelector(n.Fun, name, "New") {
				out = append(out, newReason(t, dir, name, n))
			}
		case *ast.SelectorExpr:
			if sentinel := selectedName(n, name); isSentinel(sentinel) {
				e, known := classificationByName[sentinel]
				if !known {
					t.Fatalf(
						"%s uses errs.%s, which doccheck does not know: add it to classificationByName",
						dir,
						sentinel,
					)
				}
				out = append(out, Reason{Name: e.Reason(), Kind: e.Kind(), Dir: dir})
			}
		}
		return true
	})
	return out
}

func newReason(t testing.TB, dir, errsName string, call *ast.CallExpr) Reason {
	t.Helper()
	if len(call.Args) < 2 {
		t.Fatalf("%s: errs.New needs a kind and a reason", dir)
	}
	kindSel, ok := call.Args[0].(*ast.SelectorExpr)
	kind, known := kindByName[selectedName(kindSel, errsName)]
	if !ok || !known {
		t.Fatalf("%s: the kind of an errs.New call must be written as errs.<Kind>", dir)
	}
	lit, ok := call.Args[1].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		t.Fatalf("%s: the reason of an errs.New call must be a string literal", dir)
	}
	reason, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return Reason{Name: reason, Kind: kind, Dir: dir}
}

type Const struct {
	Name string
	Type string // the declared type, such as "OrderStatus", or "" if untyped
}

// Consts skips the package's test files.
func Consts(t testing.TB, dir string) []Const {
	t.Helper()
	var out []Const
	for _, file := range handWrittenGoFiles(t, filepath.Join(Root(t), filepath.FromSlash(dir))) {
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
				out = append(out, constsIn(gen)...)
			}
		}
	}
	return out
}

func constsIn(block *ast.GenDecl) []Const {
	var out []Const
	typ := ""
	for _, spec := range block.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		switch {
		case vs.Type != nil:
			typ = typeName(vs.Type)
		case len(vs.Values) > 0:
			typ = "" // explicit values without a type start an untyped run
		}
		for _, n := range vs.Names {
			out = append(out, Const{Name: n.Name, Type: typ})
		}
	}
	return out
}

func typeName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// packageFiles yields the non-test files of the one package in dir, with that
// directory relative to the module's root.
func packageFiles(t testing.TB, dir string) iter.Seq2[*ast.File, string] {
	t.Helper()
	rel, err := filepath.Rel(Root(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	rel = filepath.ToSlash(rel)
	return func(yield func(*ast.File, string) bool) {
		for fileDir, file := range handWrittenGoFiles(t, dir) {
			if fileDir == rel && !yield(file, rel) {
				return
			}
		}
	}
}

// handWrittenGoFiles yields each non-test file under dir with the directory of
// its package.
func handWrittenGoFiles(t testing.TB, dir string) iter.Seq2[string, *ast.File] {
	t.Helper()
	root := Root(t)
	return func(yield func(string, *ast.File) bool) {
		fset := token.NewFileSet()
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return skipForeignDir(dir, path, d.Name())
			}
			file, err := parseHandWritten(fset, path)
			if err != nil || file == nil {
				return err
			}
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			if !yield(filepath.ToSlash(rel), file) {
				return filepath.SkipAll
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// skipForeignDir skips testdata, hidden directories and nested modules.
func skipForeignDir(root, path, name string) error {
	if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || hasGoMod(path)) {
		return filepath.SkipDir
	}
	return nil
}

// parseHandWritten returns nil for a test, a generated file or a file that is
// not Go.
func parseHandWritten(fset *token.FileSet, path string) (*ast.File, error) {
	if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
		return nil, nil //nolint:nilnil // no file and no failure
	}
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil || ast.IsGenerated(file) {
		return nil, err
	}
	return file, nil
}

func hasGoMod(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

func importName(file *ast.File, path string) (string, bool) {
	for _, imp := range file.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err != nil || p != path {
			continue
		}
		if imp.Name != nil {
			return imp.Name.Name, true
		}
		return path[strings.LastIndexByte(path, '/')+1:], true
	}
	return "", false
}

// isSentinel reports whether name has the form of an error variable, such
// as ErrConflict, and not of a type, such as Error.
func isSentinel(name string) bool {
	return len(name) > 3 && strings.HasPrefix(name, "Err") && unicode.IsUpper(rune(name[3]))
}

func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && selectedName(sel, pkg) == name
}

func selectedName(sel *ast.SelectorExpr, pkg string) string {
	if sel == nil {
		return ""
	}
	if x, ok := sel.X.(*ast.Ident); ok && x.Name == pkg {
		return sel.Sel.Name
	}
	return ""
}
