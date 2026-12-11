package store

import (
	"unicode/utf8"

	"github.com/reearth/ygo/crdt"
	"github.com/reearth/ygo/encoding"
	ysync "github.com/reearth/ygo/sync"
)

const collabYTextField = "codemirror"

// encodeInitialYjsTextUpdate constructs a canonical Yjs V1 CRDT update populating
// Y.Text("codemirror") with initial UTF-8 text content. Returns nil for empty or non-UTF-8 text.
func encodeInitialYjsTextUpdate(text string) []byte {
	if text == "" || !utf8.ValidString(text) {
		return nil
	}
	doc := crdt.New()
	doc.Transact(func(txn *crdt.Transaction) {
		txn.GetText(collabYTextField).Insert(txn, 0, text, nil)
	})
	return crdt.EncodeStateAsUpdateV1(doc, nil)
}

// extractYjsUpdateV1 decodes a y-websocket sync frame ([msgType=0][syncType=1|2][varBytes(update)])
// and returns the enclosed raw Yjs V1 CRDT update bytes.
func extractYjsUpdateV1(frame []byte) ([]byte, bool) {
	if len(frame) < 3 {
		return nil, false
	}
	dec := encoding.NewDecoder(frame)
	outerType, err := dec.ReadVarUint()
	if err != nil || outerType != yjsMsgSync {
		return nil, false
	}
	syncType, payload, err := ysync.ReadSyncMessage(dec.RemainingBytes())
	if err != nil {
		return nil, false
	}
	if (syncType != ysync.MsgUpdate && syncType != ysync.MsgSyncStep2) || len(payload) == 0 {
		return nil, false
	}
	return payload, true
}

// wrapYjsUpdateFrame wraps a raw Yjs V1 update into a y-websocket binary SyncUpdate frame
// ready for direct replay over the collaboration WebSocket.
func wrapYjsUpdateFrame(v1 []byte) []byte {
	if len(v1) == 0 {
		return nil
	}
	enc := encoding.NewEncoder()
	enc.WriteVarUint(yjsMsgSync)
	enc.WriteVarUint(ysync.MsgUpdate)
	enc.WriteVarBytes(v1)
	return enc.Bytes()
}

// compactYjsUpdates merges an optional previously-compacted V1 state with a slice of raw
// y-websocket frames into a single canonical Yjs V1 CRDT update. Non-Yjs or malformed frames
// are skipped cleanly so a single bad payload never corrupts document history.
func compactYjsUpdates(baseCompacted []byte, frames [][]byte) ([]byte, bool) {
	updates := make([][]byte, 0, len(frames)+1)
	if len(baseCompacted) > 0 {
		updates = append(updates, baseCompacted)
	}
	for _, frame := range frames {
		if u, ok := extractYjsUpdateV1(frame); ok {
			updates = append(updates, u)
		}
	}
	if len(updates) == 0 {
		return nil, false
	}
	if len(updates) == 1 {
		// Validate single update by round-tripping through a Doc before trusting it.
		doc := crdt.New()
		if err := crdt.ApplyUpdateV1(doc, updates[0], nil); err == nil {
			return crdt.EncodeStateAsUpdateV1(doc, nil), true
		}
		return nil, false
	}
	if merged, err := crdt.MergeUpdatesV1(updates...); err == nil && len(merged) > 0 {
		return merged, true
	}
	// Fallback: apply valid updates one by one so one corrupt frame cannot discard valid edits.
	doc := crdt.New()
	applied := 0
	for _, u := range updates {
		if err := crdt.ApplyUpdateV1(doc, u, nil); err == nil {
			applied++
		}
	}
	if applied == 0 {
		return nil, false
	}
	return crdt.EncodeStateAsUpdateV1(doc, nil), true
}
