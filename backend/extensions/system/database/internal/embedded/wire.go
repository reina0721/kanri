package embedded

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/wiremessage"
)

const maxFrameBytes = 48 * 1024 * 1024

func (e *Engine) serveConn(conn net.Conn) {
	defer func() {
		_ = conn.Close() // best-effort pipe teardown after loop terminates
		e.untrackConn(conn)
		e.wg.Done()
	}()

	var header [16]byte
	for {
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
		msgLen := int32(binary.LittleEndian.Uint32(header[0:4]))
		if msgLen < 16 || msgLen > maxFrameBytes {
			return
		}
		buf := make([]byte, msgLen)
		copy(buf[:16], header[:])
		if msgLen > 16 {
			if _, err := io.ReadFull(conn, buf[16:]); err != nil {
				return
			}
		}

		_, reqID, _, opCode, body, ok := wiremessage.ReadHeader(buf)
		if !ok {
			return
		}

		var reply []byte
		switch opCode {
		case wiremessage.OpMsg:
			resp, sendReply, err := e.handleOpMsg(reqID, body)
			if err != nil {
				return
			}
			if !sendReply {
				continue
			}
			reply = resp
		case wiremessage.OpQuery:
			resp, err := e.handleOpQuery(reqID, body)
			if err != nil {
				return
			}
			reply = resp
		default:
			return
		}

		if err := writeAll(conn, reply); err != nil {
			return
		}
	}
}

func (e *Engine) handleOpMsg(reqID int32, body []byte) ([]byte, bool, error) {
	flags, rem, ok := wiremessage.ReadMsgFlags(body)
	if !ok {
		return nil, false, fmt.Errorf("invalid OP_MSG flags")
	}
	if flags&wiremessage.ChecksumPresent != 0 {
		if len(rem) < 4 {
			return nil, false, fmt.Errorf("truncated OP_MSG checksum")
		}
		rem = rem[:len(rem)-4]
	}

	var cmdDoc bson.D
	sequences := make(map[string][]bson.D)

	for len(rem) > 0 {
		stype, next, ok := wiremessage.ReadMsgSectionType(rem)
		if !ok {
			return nil, false, fmt.Errorf("invalid OP_MSG section type")
		}
		rem = next
		switch stype {
		case wiremessage.SingleDocument:
			rawDoc, after, ok := wiremessage.ReadMsgSectionSingleDocument(rem)
			if !ok {
				return nil, false, fmt.Errorf("invalid OP_MSG single document")
			}
			rem = after
			if err := bson.Unmarshal(rawDoc, &cmdDoc); err != nil {
				return nil, false, err
			}
		case wiremessage.DocumentSequence:
			id, rawDocs, after, ok := wiremessage.ReadMsgSectionDocumentSequence(rem)
			if !ok {
				return nil, false, fmt.Errorf("invalid OP_MSG document sequence")
			}
			rem = after
			docs := make([]bson.D, 0, len(rawDocs))
			for _, rd := range rawDocs {
				var d bson.D
				if err := bson.Unmarshal(rd, &d); err != nil {
					return nil, false, err
				}
				docs = append(docs, d)
			}
			sequences[id] = append(sequences[id], docs...)
		default:
			return nil, false, fmt.Errorf("unsupported OP_MSG section type %d", stype)
		}
	}

	replyDoc := e.handleCommand(cmdDoc, sequences)
	if flags&wiremessage.MoreToCome != 0 {
		return nil, false, nil
	}
	rawReply, err := bson.Marshal(replyDoc)
	if err != nil {
		return nil, false, err
	}
	idx, msg := wiremessage.AppendHeaderStart(nil, wiremessage.NextRequestID(), reqID, wiremessage.OpMsg)
	msg = wiremessage.AppendMsgFlags(msg, 0)
	msg = wiremessage.AppendMsgSectionType(msg, wiremessage.SingleDocument)
	msg = append(msg, rawReply...)
	msg = bsonUpdateLength(msg, idx)
	return msg, true, nil
}

func (e *Engine) handleOpQuery(reqID int32, body []byte) ([]byte, error) {
	_, rem, ok := wiremessage.ReadQueryFlags(body)
	if !ok {
		return nil, fmt.Errorf("invalid OP_QUERY flags")
	}
	_, rem, ok = wiremessage.ReadQueryFullCollectionName(rem)
	if !ok {
		return nil, fmt.Errorf("invalid OP_QUERY collection")
	}
	_, rem, ok = wiremessage.ReadQueryNumberToSkip(rem)
	if !ok {
		return nil, fmt.Errorf("invalid OP_QUERY skip")
	}
	_, rem, ok = wiremessage.ReadQueryNumberToReturn(rem)
	if !ok {
		return nil, fmt.Errorf("invalid OP_QUERY return")
	}
	rawQuery, _, ok := wiremessage.ReadQueryQuery(rem)
	if !ok {
		return nil, fmt.Errorf("invalid OP_QUERY body")
	}
	var cmdDoc bson.D
	if err := bson.Unmarshal(rawQuery, &cmdDoc); err != nil {
		return nil, err
	}
	replyDoc := e.handleCommand(cmdDoc, nil)
	rawReply, err := bson.Marshal(replyDoc)
	if err != nil {
		return nil, err
	}
	idx, msg := wiremessage.AppendHeaderStart(nil, wiremessage.NextRequestID(), reqID, wiremessage.OpReply)
	msg = wiremessage.AppendReplyFlags(msg, 0)
	msg = wiremessage.AppendReplyCursorID(msg, 0)
	msg = wiremessage.AppendReplyStartingFrom(msg, 0)
	msg = wiremessage.AppendReplyNumberReturned(msg, 1)
	msg = append(msg, rawReply...)
	msg = bsonUpdateLength(msg, idx)
	return msg, nil
}

func bsonUpdateLength(msg []byte, startIdx int32) []byte {
	length := int32(len(msg)) - startIdx
	binary.LittleEndian.PutUint32(msg[startIdx:startIdx+4], uint32(length))
	return msg
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}
