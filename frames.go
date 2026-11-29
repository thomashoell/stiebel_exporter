package main

import (
	"encoding/binary"
	"fmt"
	"log/slog"

	"github.com/brutella/can"

	"github.com/thomashoell/stiebel_exporter/stiebel"
)

// Frame log (-log-frames): every frame on the bus as one log line, decoded, for the analysis of registers –
// e.g. with Loki: {unit="stiebel_exporter.service"} |= "msg=frame" | logfmt | index="0x0199".

var messageTypes = map[byte]string{
	stiebel.Write:         "write",
	stiebel.Read:          "read",
	stiebel.Response:      "response",
	stiebel.Ack:           "ack",
	stiebel.WriteAck:      "write_ack",
	stiebel.WriteRespond:  "write_respond",
	stiebel.System:        "system",
	stiebel.SystemRespond: "system_respond",
}

// frameLogger returns a bus handler that logs every frame with sender, receiver, type, index, the name from the
// Elster table and, for writes and responses, the raw and the decoded value. The frame itself is logged in the
// candump -L format (e.g. 500#9200FA01990046).
func frameLogger(logger *slog.Logger) can.HandlerFunc {
	return func(frm can.Frame) {
		length := min(int(frm.Length), len(frm.Data))
		data := frm.Data[:length]
		attrs := []any{"frame", fmt.Sprintf("%03X#%X", frm.ID, data), "sender", fmt.Sprintf("0x%03X", frm.ID)}

		msg, err := stiebel.ParseMessage(data)
		if err != nil {
			logger.Info("frame", append(attrs, "error", err.Error())...)
			return
		}
		typ, ok := messageTypes[msg.Type]
		if !ok {
			typ = fmt.Sprintf("0x%X", msg.Type)
		}
		attrs = append(attrs,
			"receiver", fmt.Sprintf("0x%03X", msg.Receiver),
			"type", typ,
			"index", fmt.Sprintf("0x%04X", msg.Index),
		)

		valueType := stiebel.TypeNone
		if r := stiebel.Reading(msg.Index); r != nil {
			attrs = append(attrs, "name", r.Name)
			valueType = r.Type
		}
		if msg.Type != stiebel.Read && len(msg.Value) == 2 {
			attrs = append(attrs, "raw", fmt.Sprintf("0x%04X", binary.BigEndian.Uint16(msg.Value)))
			if v, err := stiebel.DecodeFloat(msg.Value, valueType); err == nil {
				attrs = append(attrs, "value", v)
			}
		}
		logger.Info("frame", attrs...)
	}
}
