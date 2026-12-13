package projection_test

import (
	"reflect"
	"testing"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/projection"
)

// The same records are read from durable history and served directly as JSON.
func TestProjectionContract(t *testing.T) {
	for _, pair := range [][2]any{
		{projection.CurrentStatus{}, api.SloCurrentStatus{}},
		{projection.Detail{}, api.SloOperationalDetail{}},
		{projection.OverviewPage{}, api.SloOperationalOverviewPage{}},
		{projection.Evaluation{}, api.SloEvaluation{}},
		{projection.HistoryValuePage{}, api.SloHistoryValuePage{}},
		{projection.PreparationPage{}, api.SloPreparationPage{}},
		{projection.SliMeasurementBucket{}, api.SliMeasurementBucket{}},
	} {
		model := reflect.TypeOf(pair[0])
		checkShape(t, model.Name(), model, reflect.TypeOf(pair[1]))
	}
}

func checkShape(t *testing.T, path string, model, wire reflect.Type) {
	t.Helper()
	if model == wire {
		return
	}
	if model.Kind() != wire.Kind() {
		t.Fatalf("%s: %v differs from %v", path, model, wire)
	}
	switch model.Kind() {
	case reflect.Pointer, reflect.Slice:
		checkShape(t, path, model.Elem(), wire.Elem())
	case reflect.Struct:
		if model.NumField() != wire.NumField() {
			t.Fatalf("%s: field count differs from %v", path, wire)
		}
		for field := range model.Fields() {
			other, ok := wire.FieldByName(field.Name)
			if !ok || field.Tag.Get("json") != other.Tag.Get("json") {
				t.Fatalf("%s.%s: missing or changed JSON tag", path, field.Name)
			}
			checkShape(t, path+"."+field.Name, field.Type, other.Type)
		}
	case reflect.String, reflect.Int:
		// HTTP enums have named scalar types.
	default:
		t.Fatalf("%s: unexpected type change from %v to %v", path, model, wire)
	}
}
