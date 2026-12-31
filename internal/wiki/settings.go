package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"

	"strings"

	"github.com/Grandolosch/Neues-Wiki/internal/config"
	"github.com/Grandolosch/Neues-Wiki/internal/markup"
	"github.com/Grandolosch/Neues-Wiki/internal/pages"
)

const settingsName = "wiki"

// setup sind die geltenden Einstellungen und was sich aus ihnen ergibt.
type setup struct {
	cfg      config.Config
	renderer *markup.Renderer
	renderID string // ändert er sich, müssen alle Seiten neu umgewandelt werden
}

func newSetup(cfg config.Config) *setup {
	return &setup{
		cfg:      cfg,
		renderer: markup.New(markup.Options{ExternalNewTab: cfg.ExternalNewTab, LabelFirst: cfg.LabelFirst, Location: cfg.Location()}),
		renderID: fmt.Sprintf("%d-%t-%t-%t-%s", markup.Version, cfg.ExternalNewTab, cfg.LabelFirst, cfg.Underscores, cfg.TimeZone),
	}
}

func (s *Service) setup() *setup { return s.config.Load() }

func (s *Service) cfg() *config.Config { return &s.setup().cfg }

// Config liefert die geltenden Einstellungen. Sie dürfen nicht verändert werden.
func (s *Service) Config() *config.Config { return s.cfg() }

func (s *Service) loadSettings(ctx context.Context) error {
	cfg := s.base
	var changed map[string]json.RawMessage
	found, err := s.db.Setting(ctx, settingsName, &changed)
	if err != nil {
		return err
	}
	if found {
		if cfg.Settings, err = cfg.Settings.With(changed); err != nil {
			return err
		}
	}
	s.config.Store(newSetup(cfg))
	return nil
}

// ChangeSettings ändert die Einstellungen. Wirken sie auf den Text der
// Seiten, werden alle neu umgewandelt.
func (s *Service) ChangeSettings(ctx context.Context, change func(*config.Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	old := s.setup()
	cfg := old.cfg
	change(&cfg.Settings)
	if err := cfg.Check(); err != nil {
		return UserError(sentence(err))
	}
	changed, err := cfg.Changed(s.base.Settings)
	if err != nil {
		return err
	}
	if err := s.db.SetSetting(ctx, settingsName, changed); err != nil {
		return err
	}
	next := newSetup(cfg)
	s.config.Store(next)
	if next.renderID == old.renderID {
		return nil
	}
	s.refreshResolver()
	s.stale = true
	begin := time.Now()
	if err := s.syncIndex(ctx); err != nil {
		return err // Watch holt es nach
	}
	s.step("umgewandelt in " + time.Since(begin).String())
	return nil
}

// sanitize macht aus einer Eingabe den Namen einer Seite, wie es die
// Einstellungen verlangen.
func (s *Service) sanitize(name string) (string, error) {
	name, err := pages.Sanitize(name)
	if err != nil {
		return "", err
	}
	if s.cfg().Underscores {
		name = pages.Spaced(name)
	}
	if s.cfg().Capitalize && !pages.IsSystem(name) {
		parts := strings.Split(name, "/")
		for i, p := range parts {
			r, n := utf8.DecodeRuneInString(p)
			parts[i] = string(unicode.ToUpper(r)) + p[n:]
		}
		name = strings.Join(parts, "/")
	}
	return pages.Sanitize(name)
}
