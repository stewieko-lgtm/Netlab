package runtime

import (
	"errors"
	"testing"

	"github.com/stewieko-lgtm/netlab/internal/model"
)

func TestValidateSpec(t *testing.T) {
	ok := NodeSpec{LabID: "lab1", NodeID: "pc-1", Kind: model.KindPC, Env: map[string]string{"_A1": "x", "PATH": "/bin"}}
	if err := ValidateSpec(ok); err != nil {
		t.Fatal(err)
	}
	for _, k := range []model.NodeKind{model.KindSwitch, model.KindInternet} {
		s := ok
		s.Kind = k
		if err := ValidateSpec(s); !errors.Is(err, ErrUnsupportedKind) {
			t.Errorf("%s: %v", k, err)
		}
	}
	for _, bad := range []NodeSpec{
		{LabID: "", NodeID: "a", Kind: model.KindPC},
		{LabID: "a b", NodeID: "a", Kind: model.KindPC},
		{LabID: "a", NodeID: "../x", Kind: model.KindPC},
		{LabID: "a", NodeID: "a", Kind: "foo"},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"1A": "x"}},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"A=B": "x"}},
		{LabID: "a", NodeID: "a", Kind: model.KindPC, Env: map[string]string{"": "x"}},
	} {
		if ValidateSpec(bad) == nil {
			t.Errorf("%+v reddedilmeli", bad)
		}
	}
}
