package installconfig_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/wikey/chorus-review/internal/bundle"
	"github.com/wikey/chorus-review/internal/installconfig"
	"github.com/wikey/chorus-review/internal/store"
)

var _ func(context.Context, installconfig.Input) (installconfig.Result, error) = installconfig.Materialize
var _ error = (*installconfig.InputError)(nil)
var _ error = (*installconfig.OperationError)(nil)

func TestIssue4ConsumerAPIShape(t *testing.T) {
	observed := installconfig.ObservedRegular
	completed := true
	_ = observed
	input := installconfig.Input{
		Session:         (*bundle.Session)(nil),
		SeedBinding:     bundle.UserConfigurationSeedBinding{},
		DestinationRoot: "/home/example/.config/chorus-review",
		StorageRoot:     "/home/example/.local/share/chorus-review",
	}
	result := installconfig.Result{Entries: []installconfig.Entry{{
		DestinationPath:      "config.yaml",
		Status:               installconfig.StatusFailed,
		ContentRef:           store.ContentRef{},
		ObservedType:         nil,
		PublicationCompleted: &completed,
	}}}
	inputErr := &installconfig.InputError{Class: installconfig.InvalidSeedBinding, Cause: context.Canceled}
	operationErr := &installconfig.OperationError{DestinationPath: result.Entries[0].DestinationPath, Cause: context.Canceled}
	if input.DestinationRoot == "" || len(result.Entries) != 1 || inputErr.Unwrap() == nil || operationErr.Unwrap() == nil {
		t.Fatal("issue #4 consumer could not use the installation contract")
	}

	errorType := reflect.TypeOf((*error)(nil)).Elem()
	assertExactFields(t, reflect.TypeOf(input), []fieldSpec{
		{name: "Session", valueType: reflect.TypeOf((*bundle.Session)(nil))},
		{name: "SeedBinding", valueType: reflect.TypeOf(bundle.UserConfigurationSeedBinding{})},
		{name: "DestinationRoot", valueType: reflect.TypeOf("")},
		{name: "StorageRoot", valueType: reflect.TypeOf("")},
	})
	assertExactFields(t, reflect.TypeOf(result), []fieldSpec{{name: "Entries", valueType: reflect.TypeOf([]installconfig.Entry{})}})
	assertExactFields(t, reflect.TypeOf(result.Entries[0]), []fieldSpec{
		{name: "DestinationPath", valueType: reflect.TypeOf("")},
		{name: "Status", valueType: reflect.TypeOf(installconfig.Status(""))},
		{name: "ContentRef", valueType: reflect.TypeOf(store.ContentRef{})},
		{name: "ObservedType", valueType: reflect.TypeOf((*installconfig.ObservedType)(nil))},
		{name: "PublicationCompleted", valueType: reflect.TypeOf((*bool)(nil))},
	})
	assertExactFields(t, reflect.TypeOf(*inputErr), []fieldSpec{
		{name: "Class", valueType: reflect.TypeOf(installconfig.InputErrorClass(""))},
		{name: "Cause", valueType: errorType},
	})
	assertExactFields(t, reflect.TypeOf(*operationErr), []fieldSpec{
		{name: "DestinationPath", valueType: reflect.TypeOf("")},
		{name: "Cause", valueType: errorType},
	})

	assertStrings(t, []string{
		string(installconfig.StatusCreated), string(installconfig.StatusPreserved), string(installconfig.StatusConflict), string(installconfig.StatusFailed), string(installconfig.StatusUnattempted),
	}, []string{"created", "preserved", "conflict", "failed", "unattempted"})
	assertStrings(t, []string{
		string(installconfig.ObservedRegular), string(installconfig.ObservedSymlink), string(installconfig.ObservedDirectory), string(installconfig.ObservedSpecial),
	}, []string{"regular", "symlink", "directory", "special"})
	assertStrings(t, []string{
		string(installconfig.InvalidContext), string(installconfig.InvalidSeedBinding), string(installconfig.InvalidDestinationRoot), string(installconfig.InvalidStorageRoot), string(installconfig.UnsupportedPlatform),
	}, []string{"invalid_context", "invalid_seed_binding", "invalid_destination_root", "invalid_storage_root", "unsupported_platform"})
}

type fieldSpec struct {
	name      string
	valueType reflect.Type
}

func assertExactFields(t *testing.T, value reflect.Type, fields []fieldSpec) {
	t.Helper()
	if value.NumField() != len(fields) {
		t.Fatalf("%s has %d fields, want %d", value, value.NumField(), len(fields))
	}
	for index, want := range fields {
		field := value.Field(index)
		if field.Name != want.name || field.Type != want.valueType || field.Tag != "" {
			t.Fatalf("%s field %d = %s %s tag %q, want %s %s with no tag", value, index, field.Name, field.Type, field.Tag, want.name, want.valueType)
		}
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("values=%q want=%q", got, want)
	}
}
