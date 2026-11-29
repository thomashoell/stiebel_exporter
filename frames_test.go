package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/brutella/can"
)

func frame(id uint32, data ...byte) can.Frame {
	frm := can.Frame{ID: id, Length: uint8(len(data))}
	copy(frm.Data[:], data)
	return frm
}

func TestFrameLogger(t *testing.T) {
	tests := []struct {
		name string
		frm  can.Frame
		want []string
		not  []string
	}{
		{
			// the heat module answers the manager: SOFTWARE_NUMMER 70 (candump 2026-11-28)
			"response", frame(0x500, 0x92, 0x00, 0xFA, 0x01, 0x99, 0x00, 0x46),
			[]string{"msg=frame", "frame=500#9200FA01990046", "sender=0x500", "receiver=0x480", "type=response",
				"index=0x0199", "name=SOFTWARE_NUMMER", "raw=0x0046", "value=70"},
			nil,
		},
		{
			"read request", frame(0x680, 0x31, 0x00, 0xFA, 0x00, 0x0C),
			[]string{"sender=0x680", "receiver=0x180", "type=read", "index=0x000C", "name=AUSSENTEMP"},
			[]string{"raw=", "value="},
		},
		{
			// the control panel writes Eco-Betrieb to the manager
			"write", frame(0x100, 0x90, 0x00, 0xFA, 0x01, 0x12, 0x04, 0x00),
			[]string{"sender=0x100", "receiver=0x480", "type=write", "index=0x0112", "raw=0x0400"},
			nil,
		},
		{
			"no value", frame(0x180, 0xD2, 0x00, 0xFA, 0x00, 0x0C, 0x80, 0x00),
			[]string{"type=response", "raw=0x8000"},
			[]string{"value="},
		},
		{
			"short frame", frame(0x180, 0xD2),
			[]string{"frame=180#D2", "sender=0x180", "error="},
			[]string{"index="},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			frameLogger(slog.New(slog.NewTextHandler(&buf, nil)))(tt.frm)
			line := buf.String()
			for _, want := range tt.want {
				if !strings.Contains(line, want) {
					t.Errorf("missing %q in %s", want, line)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(line, not) {
					t.Errorf("unexpected %q in %s", not, line)
				}
			}
		})
	}
}
