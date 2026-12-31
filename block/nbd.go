package block

import (
	"encoding/binary"
	"errors"
	"io"
)

const RequestMagic = 0x25609513
const ReplyMagic = 0x67446698

// Serve handles the fixed NBD transmission phase on an already connected
// stream. It does not negotiate exports or accept network connections.
// Later frames remain in the transport while one handle is outstanding.
func (d *Device) Serve(stream io.ReadWriter, between func()) error {
	var order = binary.BigEndian
	for {
		var h [28]byte
		if _, err := io.ReadFull(stream, h[:]); err != nil {
			return err
		}
		if order.Uint32(h[:]) != RequestMagic {
			return errors.New("bad nbd magic")
		}
		r := Request{Op: order.Uint32(h[4:]), Handle: order.Uint64(h[8:]), Offset: order.Uint64(h[16:]), Length: order.Uint32(h[24:])}
		if r.Op == Disconnect {
			return nil
		}
		if r.Length > MaxRequest || (r.Op != Read && r.Op != Write && r.Op != Flush) {
			return ErrInvalid
		}
		if r.Op == Write {
			r.Data = make([]byte, r.Length)
			if _, err := io.ReadFull(stream, r.Data); err != nil {
				return err
			}
		}
		data, err := d.Do(r, between)
		var reply [16]byte
		order.PutUint32(reply[:], ReplyMagic)
		order.PutUint64(reply[8:], r.Handle)
		if err != nil {
			order.PutUint32(reply[4:], 5)
		} // EIO
		if _, e := stream.Write(reply[:]); e != nil {
			return e
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			return err
		}
		if len(data) > 0 {
			if _, e := stream.Write(data); e != nil {
				return e
			}
		}
	}
}
