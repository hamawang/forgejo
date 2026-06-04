package lfs

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"

	"forgejo.org/modules/log"
)

type PktLine []byte

const (
	MaxPacketLength = 65516
)

var (
	flushPkt = PktLine("0000")
	delimPkt = PktLine("0001")
)

type PktAdapter struct {
	r *bufio.Reader
	w *bufio.Writer
}

func NewPktAdapter(r io.Reader, w io.Writer) *PktAdapter {
	return &PktAdapter{r: bufio.NewReader(r), w: bufio.NewWriter(w)}
}

func (p *PktAdapter) readPacket() ([]byte, int, error) {
	var pktLenHex [4]byte
	if byteRead, err := p.r.Read(pktLenHex[:]); err != nil {
		return nil, 0, err
	} else if byteRead != 4 {
		return nil, 0, fmt.Errorf("Cannot read pkt length: must received 4 bytes but only got %d", byteRead)
	}
	pktLen, err := strconv.ParseInt(string(pktLenHex[:]), 16, 0)
	if err != nil {
		return nil, 0, errors.New("failed to parse packet length")
	}

	if pktLen <= 1 {
		return nil, int(pktLen), nil
	}
	if pktLen < 4 {
		return nil, int(pktLen), fmt.Errorf("Packet length is too small: %d must be >4", pktLen)
	}

	pkt, err := io.ReadAll(io.LimitReader(p.r, pktLen-4))
	if err != nil {
		return nil, 0, fmt.Errorf("Failed to read pkt: %s", err)
	}
	return pkt, int(pktLen), err
}

func (p *PktAdapter) Read() ([][]byte, error) {
	var list [][]byte
	for {
		pkt, pktLen, err := p.readPacket()
		log.Debug("Received packet of size %d: %s", pktLen, string(pkt))
		if err != nil {
			return nil, fmt.Errorf("Failed to read packet: %v", err)
		}
		if pktLen == 0 { // flush pkt
			break
		} else if pktLen == 1 { // delim pkt
			list = append(list, nil)
		} else {
			list = append(list, pkt)
		}
	}
	return list, nil
}

func (p *PktAdapter) NewPktLine(data []byte) (PktLine, error) {
	if len(data) > MaxPacketLength {
		return nil, fmt.Errorf("Packet length is too big (%d > %d)", len(data), MaxPacketLength)
	}
	return slices.Concat(fmt.Appendf(nil, "%04x", len(data)+4), data), nil
}

func (p *PktAdapter) NewStrPktLine(msg string) (PktLine, error) {
	return p.NewPktLine([]byte(msg + "\n"))
}

func (p *PktAdapter) WriteData(data []byte) error {
	packet, err := p.NewPktLine(data)
	if err != nil {
		return err
	}
	return p.Write(packet)
}

func (p *PktAdapter) Write(packet PktLine) error {
	log.Debug("pkt sending: %q", packet)
	_, err := p.w.Write(packet)
	return err
}

func (p *PktAdapter) WriteDelim() error {
	log.Debug("pkt sending delimpkt: %q", delimPkt)
	_, err := p.w.Write(delimPkt)
	return err
}

func (p *PktAdapter) WriteFlush() error {
	log.Debug("pkt sending flushpkt: %q", flushPkt)
	if _, err := p.w.Write(flushPkt); err != nil {
		return fmt.Errorf("Error sending flushPkt: %v", err)
	}
	return p.w.Flush()
}

func (p *PktAdapter) WriteStr(msg string) error {
	packet, err := p.NewStrPktLine(msg)
	if err != nil {
		return err
	}
	return p.Write(packet)
}

func (p *PktAdapter) WriteHTTPOK() error {
	if err := p.WriteStr("status 200"); err != nil {
		return err
	}
	return p.WriteFlush()
}

func (p *PktAdapter) WriteSplitPacket(packets ...PktLine) error {
	if len(packets) == 0 {
		return nil
	}

	if err := p.Write(packets[0]); err != nil {
		return err
	}
	if len(packets) > 1 {
		for _, pkt := range packets[1:] {
			if err := p.WriteDelim(); err != nil {
				return err
			}
			if err := p.Write(pkt); err != nil {
				return err
			}
		}
	}
	return p.WriteFlush()
}

func (p *PktAdapter) WriteHTTPError(status int, msg string) error {
	statusPkt, err := p.NewPktLine(fmt.Appendf(nil, "status %d\n", status))
	if err != nil {
		return err
	}
	msgPkt, err := p.NewStrPktLine(msg)
	if err != nil {
		return err
	}
	return p.WriteSplitPacket(statusPkt, msgPkt)
}
