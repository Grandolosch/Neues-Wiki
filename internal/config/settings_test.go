package config

import (
	"reflect"
	"testing"
)

func TestChangedSettings(t *testing.T) {
	base := Default().Settings
	base.Menu = []MenuItem{{Title: "Alt", Target: "Alt", Symbol: "stern"}, {Title: "Zwei", Target: "Zwei"}}
	mine := base
	mine.Name = "Anders"
	mine.Menu = []MenuItem{{Title: "Neu", Target: "Neu"}}
	changed, err := mine.Changed(base)
	if err != nil || len(changed) != 2 {
		t.Fatal(changed, err)
	}
	// Eine spätere Änderung an der Datei wirkt weiter, wo niemand widerspricht.
	base.Description = "Aus der Datei"
	got, err := base.With(changed)
	mine.Description = "Aus der Datei"
	if err != nil || !reflect.DeepEqual(got.Menu, mine.Menu) || got.Name != "Anders" || got.Description != "Aus der Datei" {
		t.Errorf("%+v %v", got, err)
	}
	if base.Menu[0].Title != "Alt" {
		t.Error("die Vorgabe wurde verändert")
	}
}

func TestCheckSettings(t *testing.T) {
	for name, change := range map[string]func(*Settings){
		"leerer Name":     func(s *Settings) { s.Name = " " },
		"Startansicht":    func(s *Settings) { s.StartView = "xyz" },
		"Sprache":         func(s *Settings) { s.Language = "deutsch!" },
		"Baum":            func(s *Settings) { s.Tree.Depth = 0 },
		"Menü ohne Ziel":  func(s *Settings) { s.Menu = []MenuItem{{Title: "x"}} },
		"Nachrichtenform": func(s *Settings) { s.MessageMode = "" },
	} {
		s := Default().Settings
		change(&s)
		if s.Check() == nil {
			t.Error(name, "angenommen")
		}
	}
	s := Default().Settings
	s.Menu = []MenuItem{{Target: "Quellen/Brief "}, {Line: true, Title: "weg"}, {Target: "https://example.org/a_b"}, {Title: "Böse", Target: "javascript:alert(1)"}}
	if err := s.Check(); err != nil || s.Menu[0].Title != "Brief" || s.Menu[1].Title != "" || IsAddress(s.Menu[3].Target) || !IsAddress(s.Menu[2].Target) {
		t.Errorf("%+v %v", s.Menu, err)
	}
}
