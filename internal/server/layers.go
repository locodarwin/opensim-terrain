package server

import (
	"context"
	"net/http"

	"github.com/locodarwin/opensim-terrain/internal/store"
	"github.com/locodarwin/opensim-terrain/internal/terrain"
)

// layerChange is one thing to do to a map's layers. ID is the layer; a feature
// without one is new.
type layerChange struct {
	Rev     int              `json:"rev"`
	Try     bool             `json:"try"` // only show what it would do
	ID      string           `json:"id"`
	Feature *terrain.Feature `json:"feature"`
	Delete  bool             `json:"delete"`
	Hidden  *bool            `json:"hidden"`
	To      *int             `json:"to"`
	Name    *string          `json:"name"`
	Lift    bool             `json:"lift"`  // take the selected ground up, to be moved
	Paste   string           `json:"paste"` // a piece of ground that was copied
	At      terrain.Point    `json:"at"`    // where to put its middle
	Turn    *turn            `json:"turn"`
}

// turn turns or mirrors the whole map.
type turn struct {
	Turn   int  `json:"turn"` // quarters, clockwise
	FlipEW bool `json:"flipEW"`
	FlipNS bool `json:"flipNS"`
}

// apply gives the name of the undo step, and the layer that was drawn.
func (c layerChange) apply(t *store.Stack) (label, drawn string, err error) {
	switch {
	case c.Feature != nil:
		drawn, err = t.Draw(c.ID, *c.Feature)
		label = "drawing the " + c.Feature.Kind
		if c.ID != "" {
			label = "changing the " + c.Feature.Kind
		}
	case c.Delete:
		label, err = t.Delete(c.ID)
		label = "deleting " + label
	case c.Hidden != nil:
		label, err = t.Hide(c.ID, *c.Hidden)
		if *c.Hidden {
			label = "hiding " + label
		} else {
			label = "showing " + label
		}
	case c.To != nil:
		label, err = t.Move(c.ID, *c.To)
		label = "moving " + label
	case c.Name != nil:
		label, err = "renaming "+store.CleanName(*c.Name), t.Rename(c.ID, *c.Name)
	case c.Lift:
		label = "moving ground"
		drawn, err = t.Lift()
	case c.Paste != "":
		label = "pasting ground"
		drawn, err = t.Paste(c.Paste, c.At)
	case c.Turn != nil:
		label = "turning the map"
		if c.Turn.FlipEW || c.Turn.FlipNS {
			label = "flipping the map"
		}
		err = t.Place(terrain.Placement{Size: t.Size(), Turn: c.Turn.Turn, FlipEW: c.Turn.FlipEW, FlipNS: c.Turn.FlipNS}, 0)
	default:
		err = badRequest("the request doesn't say what to change")
	}
	return label, drawn, err
}

// copyGround keeps the selected ground for pasting.
func (s *server) copyGround(w http.ResponseWriter, r *http.Request) error {
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	c, err := s.store.Copy(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return sendJSON(w, c)
}

// changeLayers draws, moves, hides or deletes a layer. The answer says which
// was drawn and how the map is now, with the tiles that changed.
func (s *server) changeLayers(w http.ResponseWriter, r *http.Request) error {
	var c layerChange
	if err := readJSON(w, r, &c); err != nil {
		return err
	}
	if !s.enter(r) {
		return nil
	}
	defer s.leave()
	id := r.PathValue("id")
	var drawn string
	if c.Try {
		_, p, err := s.store.Try(r.Context(), id, 1, func(t *store.Stack) (err error) {
			_, _, err = c.apply(t)
			return err
		})
		if err != nil {
			return err
		}
		return sendPatch(w, struct{}{}, p)
	}
	// Once asked for, it is saved even if the page is closed.
	m, p, err := s.store.Restack(context.WithoutCancel(r.Context()), id, c.Rev, func(t *store.Stack) (label string, err error) {
		label, drawn, err = c.apply(t)
		return label, err
	})
	if err != nil {
		return err
	}
	return sendPatch(w, struct {
		Map   mapView `json:"map"`
		Drawn string  `json:"drawn"`
	}{view(m), drawn}, p)
}
