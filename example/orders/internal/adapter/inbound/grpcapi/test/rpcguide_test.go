package grpcapi_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/yourorg/common/config"
	"github.com/yourorg/common/doccheck"
	"github.com/yourorg/common/errs"
	ordersv1 "github.com/yourorg/contracts/gen/orders/v1"
	"github.com/yourorg/orders/internal/adapter/inbound/grpcapi"
	"github.com/yourorg/orders/internal/port/inbound/commands"
	"github.com/yourorg/orders/pkg/auth"
	"github.com/yourorg/orders/pkg/grpcserver"
)

func TestRPCGuideMatchesTheService(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "RPC guide (gRPC)"))
	permissionByMethod := map[string]map[string]string{}
	for _, row := range rows {
		permissionByMethod[doccheck.Text(row["RPC"])] = row
	}
	methods := ordersv1.File_orders_v1_orders_proto.Services().ByName("OrderService").Methods()
	for i := range methods.Len() {
		m := methods.Get(i)
		name := string(m.Name())
		row, ok := permissionByMethod[name]
		if !ok {
			doccheck.Errorf(t, "docs/api.md § RPC guide does not list %s", name)
			continue
		}
		delete(permissionByMethod, name)
		if got, want := doccheck.Text(row["Request"]), string(m.Input().Name()); got != want {
			doccheck.Errorf(t, "docs/api.md § RPC guide: %s takes %s, not %s", name, want, got)
		}
		if got, want := doccheck.Text(row["Response"]), string(m.Output().Name()); got != want {
			doccheck.Errorf(t, "docs/api.md § RPC guide: %s returns %s, not %s", name, want, got)
		}
		keyed := m.Input().Fields().ByName("idempotency_key") != nil
		if got := row["Idempotency key"] == "required"; got != keyed {
			doccheck.Errorf(t, "docs/api.md § RPC guide: %s requires an idempotency key: %v, not %v", name, keyed, got)
		}
	}
	for name := range permissionByMethod {
		doccheck.Errorf(t, "docs/api.md § RPC guide lists %s, which OrderService does not have", name)
	}
}

func TestRPCGuideDescribesEveryField(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Fields"))
	documented := map[string]bool{}
	for _, row := range rows {
		documented[doccheck.Text(row["Field"])] = true
	}
	var messages []protoreflect.MessageDescriptor
	methods := ordersv1.File_orders_v1_orders_proto.Services().ByName("OrderService").Methods()
	for i := range methods.Len() {
		messages = append(messages, methods.Get(i).Input(), methods.Get(i).Output())
	}
	inContract := fieldNames(messages)
	for name := range inContract {
		if !documented[name] {
			doccheck.Errorf(t, "docs/api.md § Fields does not describe %s", name)
		}
	}
	for name := range documented {
		if !inContract[name] {
			doccheck.Errorf(t, "docs/api.md § Fields describes %s, which no message of OrderService has", name)
		}
	}
}

func fieldNames(messages []protoreflect.MessageDescriptor) map[string]bool {
	names := map[string]bool{}
	visited := map[protoreflect.FullName]bool{}
	for len(messages) > 0 {
		m := messages[len(messages)-1]
		messages = messages[:len(messages)-1]
		if visited[m.FullName()] {
			continue
		}
		visited[m.FullName()] = true
		fields := m.Fields()
		for i := range fields.Len() {
			names[string(fields.Get(i).Name())] = true
			if nested := fields.Get(i).Message(); nested != nil {
				messages = append(messages, nested)
			}
		}
	}
	return names
}

func TestOrderStatusesTableMatchesTheContract(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Order statuses"))
	documented := map[string]bool{}
	for _, row := range rows {
		httpName, grpcName := doccheck.Text(row["HTTP"]), doccheck.Text(row["gRPC"])
		documented[grpcName] = true
		if got := grpcapi.ProtoStatus(httpName).String(); got != grpcName {
			doccheck.Errorf(t, "docs/api.md § Order statuses: HTTP %s is gRPC %s, not %s", httpName, got, grpcName)
		}
	}
	values := ordersv1.OrderStatus(0).Descriptor().Values()
	for i := 1; i < values.Len(); i++ {
		if name := string(values.Get(i).Name()); !documented[name] {
			doccheck.Errorf(t, "docs/api.md § Order statuses does not list %s", name)
		}
	}
}

func TestRPCsInvokeTheirUseCases(t *testing.T) {
	h := start(t, config.Shutdown{})
	service := ordersv1.File_orders_v1_orders_proto.Services().ByName("OrderService")
	port := reflect.TypeFor[commands.OrderCommands]()
	useCaseByRPC := map[string]string{}
	for _, m := range h.server.Info()[string(service.FullName())].Methods {
		desc := service.Methods().ByName(protoreflect.Name(m.Name))
		if desc == nil {
			t.Errorf("the server registers %s, which orders.proto does not declare", m.Name)
			continue
		}
		h.orders.set(func(f *fakeOrders) { f.last = nil })
		in, out := dynamicpb.NewMessage(desc.Input()), dynamicpb.NewMessage(desc.Output())
		err := h.conn.Invoke(withToken(t.Context(), "alice"), "/"+string(service.FullName())+"/"+m.Name, in, out)
		useCase := doccheck.UseCaseOf(port, h.orders.lastCommand())
		if useCase == "" {
			t.Errorf(
				"RPC %s invoked no use case of commands.OrderCommands (does fakeOrders implement it?): %v",
				m.Name,
				err,
			)
			continue
		}
		useCaseByRPC[m.Name] = useCase
	}
	rows := doccheck.Table(
		t,
		doccheck.Section(t, doccheck.Read(t, "docs/domain.md"), "Use cases from entry point to outcome"),
	)
	doccheck.CompareBindings(t, "gRPC", useCaseByRPC, doccheck.Bindings(t, rows, "gRPC"))
}

func TestPermissionsTableMatchesThePolicies(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Permissions"))
	permissionByMethod := map[string]string{}
	for _, row := range rows {
		if method := doccheck.Text(row["gRPC"]); method != "" {
			permissionByMethod[method] = doccheck.Text(row["Permission"])
		}
	}
	for method, p := range grpcapi.Policies() {
		want := p.String()
		got, ok := permissionByMethod[method]
		switch {
		case !ok:
			doccheck.Errorf(t, "docs/api.md § Permissions does not list %s", method)
		case got != want:
			doccheck.Errorf(t, "docs/api.md § Permissions: %s needs %q, not %q", method, want, got)
		}
		delete(permissionByMethod, method)
	}
	for method := range permissionByMethod {
		doccheck.Errorf(t, "docs/api.md § Permissions lists %s, which has no policy", method)
	}
}

// canonical names a code as the docs do: INVALID_ARGUMENT for
// InvalidArgument.
func canonical(c codes.Code) string {
	var b strings.Builder
	name := c.String()
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(rune(name[i-1])) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// local holds the server's own errors, which Status may treat specially: a
// copy with the same kind and reason would not match them.
var local = map[string]error{
	grpcserver.ErrDraining.Reason(): grpcserver.ErrDraining,
}

func toStatus(err error) *status.Status {
	return grpcserver.Status(grpcapi.ErrorDomain, ordersv1.OrderService_GetOrder_FullMethodName, err)
}

func TestReasonsTableMatchesTheCodes(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Errors"))
	reasons := map[string]doccheck.Reason{}
	for _, r := range doccheck.Reasons(t) {
		reasons[r.Name] = r
		if r.Dir == "pkg/grpcserver" && local[r.Name] == nil {
			t.Fatalf("add %s to local, so this test checks its code", r.Name)
		}
	}
	for _, row := range rows {
		name, cell := doccheck.Text(row["Reason"]), doccheck.Text(row["gRPC"])
		r, ok := reasons[name]
		if !ok {
			continue // TestReasonsAreDocumented, in internal/application, reports it
		}
		if r.Dir == "pkg/jsonbody" || r.Dir == "../common/httpserver" {
			if cell != "" {
				doccheck.Errorf(t, "docs/api.md § Errors: %s exists only over HTTP, yet shows gRPC %s", name, cell)
			}
			continue
		}
		err := local[name]
		if err == nil {
			err = errs.New(r.Kind, r.Name, "the message")
		}
		st := toStatus(err)
		if got := canonical(st.Code()); got != cell {
			doccheck.Errorf(t, "docs/api.md § Errors: %s is %s over gRPC, not %q", name, got, cell)
		}
	}
}

func TestFailuresWithoutAReasonMatchTheCode(t *testing.T) {
	rows := doccheck.Table(t, doccheck.Section(t, doccheck.Read(t, "docs/api.md"), "Failures without a reason"))
	messageByCode := map[string]string{}
	for _, err := range []error{
		auth.ErrUnauthenticated, auth.ErrPermissionDenied, auth.ErrUnavailable,
		context.DeadlineExceeded, errors.New("anything unexpected"),
	} {
		st := toStatus(err)
		messageByCode[canonical(st.Code())] = st.Message()
	}
	for _, row := range rows {
		c := doccheck.Text(row["gRPC"])
		if msg := doccheck.Text(row["Message"]); messageByCode[c] != msg {
			doccheck.Errorf(t, "docs/api.md § Failures without a reason: %s says %q, not %q", c, messageByCode[c], msg)
		}
		delete(messageByCode, c)
	}
	for c, msg := range messageByCode {
		doccheck.Errorf(t, "docs/api.md § Failures without a reason does not list %s %q", c, msg)
	}
}
