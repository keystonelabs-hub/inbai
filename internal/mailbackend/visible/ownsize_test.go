// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

package visible

import "testing"

// In each message, a canvas, a video, a drawing or the like pushes "Lunch" out of a box that
// cuts off its text. Its width follows from the other side, or from none.
func TestHTMLNotesTextPushedOutByAThingWithOneSide(t *testing.T) {
	for _, tt := range []struct{ name, src string }{
		{"a canvas with its shape", cutBox + `width:300px;white-space:nowrap"><canvas width="40" height="4" style="height:30px"></canvas>Lunch</div>`},
		{"a canvas without a size", cutBox + `width:300px;white-space:nowrap"><canvas></canvas>Lunch</div>`},
		{"a drawing with only a height", cutBox + `width:300px;white-space:nowrap"><svg style="height:40px"></svg>Lunch</div>`},
		{"a drawing with a width that is no number", cutBox + `width:300px;white-space:nowrap"><svg width="20." height="20"></svg>Lunch</div>`},
		{"a drawing with the shape of its view", cutBox + `width:300px;white-space:nowrap"><svg viewBox="0 0 80 10" style="height:40px"></svg>Lunch</div>`},
		{"a line in an older row, with a high canvas", cutBox + `height:60px"><div style="display:-webkit-box"><canvas height="150"></canvas> <b>Lunch</b></div></div>`},
		{"a line in an older row, after a wide space", cutBox + `width:300px;white-space:nowrap"><div style="display:-webkit-box"><span style="margin-right:310px">See</span>Lunch</div></div>`},
		{"a line in an older row, of boxes in a line", `<style>i{display:block}.a{display:inline}</style>` + cutBox + `width:300px;white-space:nowrap"><div style="display:-webkit-inline-box"><div class="a" style="margin-right:310px">See</div><div class="a">Lunch</div></div></div>`},
		{"a video with only a height", cutBox + `width:300px;white-space:nowrap"><video height="200"></video>Lunch</div>`},
		{"a frame without its width", cutBox + `width:300px;white-space:nowrap"><iframe width="40" height="20" style="width:auto"></iframe>Lunch</div>`},
		{"an object with only a height", cutBox + `width:300px;white-space:nowrap"><object height="20"></object>Lunch</div>`},
		{"a picture with a least width", cutBox + `width:300px;white-space:nowrap"><img height="20" style="display:inline-block;width:50px;min-width:100%">Lunch</div>`},
		{"a drawing that floats", cutBox + `width:300px;white-space:nowrap"><svg style="height:40px;float:left"></svg>Lunch</div>`},
		{"a video that gets no height", cutBox + `width:300px;height:100px"><div><video height="40" style="height:initial"></video></div>Lunch</div>`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, removed := HTML(tt.src); !removed {
				t.Errorf("got %q, without the note", got)
			}
		})
	}
}

func TestHTMLKeepsTextBesideAThingOfItsOwnSize(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"a canvas with its shape", cutBox + `width:300px;white-space:nowrap"><canvas width="40" height="40" style="height:20px"></canvas>Lunch</div>`, "Lunch"},
		{"a drawing with a width", cutBox + `width:300px;white-space:nowrap"><svg width="24" height="24"></svg>Lunch</div>`, "Lunch"},
		{"a drawing with the shape of its view", cutBox + `width:300px;white-space:nowrap"><svg viewBox="0 0 24 24" style="height:20px"></svg>Lunch</div>`, "Lunch"},
		{"a drawing with a height and the shape of its view", cutBox + `width:300px;white-space:nowrap"><svg viewBox="0 0 24 24" height="20"></svg>Lunch</div>`, "Lunch"},
		{"a video with a size", cutBox + `width:300px;white-space:nowrap"><video width="160" height="90"></video>Lunch</div>`, "Lunch"},
		{"an object with a size", cutBox + `width:300px;white-space:nowrap"><object width="40" height="20"></object>Lunch</div>`, "Lunch"},
		{"the parts of an older row", cutBox + `width:300px;height:20px"><div style="display:-webkit-box"><div>See you</div><div>Lunch</div></div></div>`, "See you\nLunch"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, removed := HTML(tt.src)
			if removed || got != tt.want {
				t.Errorf("got %q, removed %v, want %q", got, removed, tt.want)
			}
		})
	}
}
