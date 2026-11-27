package utils

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"sync"

	"google.golang.org/grpc/metadata"
)

type DirectStreamState[Req any, Res any] struct {
	ctx           context.Context
	clientStreams bool
	reqCh         chan *Req
	resCh         chan *Res
	headerMu      sync.RWMutex
	header        metadata.MD
	trailer       metadata.MD
	sendMu        sync.Mutex
	sendClosed    bool
	finishMu      sync.RWMutex
	finishErr     error
	finishOnce    sync.Once
}

func NewDirectStreamState[Req any, Res any](ctx context.Context, clientStreams bool) *DirectStreamState[Req, Res] {
	state := &DirectStreamState[Req, Res]{
		ctx:           ctx,
		clientStreams: clientStreams,
		resCh:         make(chan *Res),
	}
	if clientStreams {
		state.reqCh = make(chan *Req)
	}
	return state
}

func (s *DirectStreamState[Req, Res]) ClientStream() *DirectClientStream[Req, Res] {
	return &DirectClientStream[Req, Res]{state: s}
}

func (s *DirectStreamState[Req, Res]) ServerStream() *DirectServerStream[Req, Res] {
	return &DirectServerStream[Req, Res]{state: s}
}

func (s *DirectStreamState[Req, Res]) Finish(err error) {
	s.finishOnce.Do(func() {
		s.finishMu.Lock()
		s.finishErr = err
		s.finishMu.Unlock()
		close(s.resCh)
		if s.clientStreams {
			_ = s.closeSend()
		}
	})
}

func (s *DirectStreamState[Req, Res]) finishError() error {
	s.finishMu.RLock()
	defer s.finishMu.RUnlock()
	return s.finishErr
}

func (s *DirectStreamState[Req, Res]) closeSend() error {
	if !s.clientStreams {
		return nil
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.sendClosed {
		return nil
	}
	close(s.reqCh)
	s.sendClosed = true
	return nil
}

func (s *DirectStreamState[Req, Res]) sendReq(req *Req) error {
	if !s.clientStreams {
		return nil
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.sendClosed {
		return io.EOF
	}
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case s.reqCh <- req:
		return nil
	}
}

func (s *DirectStreamState[Req, Res]) recvReq() (*Req, error) {
	if !s.clientStreams {
		return nil, io.EOF
	}
	select {
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	case req, ok := <-s.reqCh:
		if !ok {
			return nil, io.EOF
		}
		return req, nil
	}
}

func (s *DirectStreamState[Req, Res]) sendResp(resp *Res) error {
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case s.resCh <- resp:
		return nil
	}
}

func (s *DirectStreamState[Req, Res]) recvResp() (*Res, error) {
	select {
	case resp, ok := <-s.resCh:
		if !ok {
			if err := s.finishError(); err != nil {
				return nil, err
			}
			return nil, io.EOF
		}
		return resp, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func (s *DirectStreamState[Req, Res]) mergeHeader(md metadata.MD) {
	if len(md) == 0 {
		return
	}
	s.headerMu.Lock()
	defer s.headerMu.Unlock()
	s.header = metadata.Join(s.header, md)
}

func (s *DirectStreamState[Req, Res]) mergeTrailer(md metadata.MD) {
	if len(md) == 0 {
		return
	}
	s.headerMu.Lock()
	defer s.headerMu.Unlock()
	s.trailer = metadata.Join(s.trailer, md)
}

func (s *DirectStreamState[Req, Res]) headerCopy() metadata.MD {
	s.headerMu.RLock()
	defer s.headerMu.RUnlock()
	return s.header.Copy()
}

func (s *DirectStreamState[Req, Res]) trailerCopy() metadata.MD {
	s.headerMu.RLock()
	defer s.headerMu.RUnlock()
	return s.trailer.Copy()
}

type DirectClientStream[Req any, Res any] struct {
	state *DirectStreamState[Req, Res]
}

func (s *DirectClientStream[Req, Res]) Header() (metadata.MD, error) {
	return s.state.headerCopy(), nil
}

func (s *DirectClientStream[Req, Res]) Trailer() metadata.MD {
	return s.state.trailerCopy()
}

func (s *DirectClientStream[Req, Res]) CloseSend() error {
	return s.state.closeSend()
}

func (s *DirectClientStream[Req, Res]) Context() context.Context {
	return s.state.ctx
}

func (s *DirectClientStream[Req, Res]) SendMsg(m any) error {
	req, ok := m.(*Req)
	if !ok {
		return fmt.Errorf("direct stream expected request %T, got %T", new(Req), m)
	}
	return s.state.sendReq(req)
}

func (s *DirectClientStream[Req, Res]) RecvMsg(m any) error {
	resp, err := s.state.recvResp()
	if err != nil {
		return err
	}
	return copyDirectStreamMessage(m, resp)
}

type DirectServerStream[Req any, Res any] struct {
	state *DirectStreamState[Req, Res]
}

func (s *DirectServerStream[Req, Res]) SetHeader(md metadata.MD) error {
	s.state.mergeHeader(md)
	return nil
}

func (s *DirectServerStream[Req, Res]) SendHeader(md metadata.MD) error {
	s.state.mergeHeader(md)
	return nil
}

func (s *DirectServerStream[Req, Res]) SetTrailer(md metadata.MD) {
	s.state.mergeTrailer(md)
}

func (s *DirectServerStream[Req, Res]) Context() context.Context {
	return s.state.ctx
}

func (s *DirectServerStream[Req, Res]) SendMsg(m any) error {
	resp, ok := m.(*Res)
	if !ok {
		return fmt.Errorf("direct stream expected response %T, got %T", new(Res), m)
	}
	return s.state.sendResp(resp)
}

func (s *DirectServerStream[Req, Res]) RecvMsg(m any) error {
	req, err := s.state.recvReq()
	if err != nil {
		return err
	}
	return copyDirectStreamMessage(m, req)
}

func copyDirectStreamMessage(dst any, src any) error {
	if dst == nil || src == nil {
		return nil
	}
	dstValue := reflect.ValueOf(dst)
	srcValue := reflect.ValueOf(src)
	if dstValue.Kind() != reflect.Pointer || dstValue.IsNil() {
		return fmt.Errorf("direct stream destination must be a non-nil pointer, got %T", dst)
	}
	if srcValue.Kind() != reflect.Pointer || srcValue.IsNil() {
		return fmt.Errorf("direct stream source must be a non-nil pointer, got %T", src)
	}
	dstElem := dstValue.Elem()
	srcElem := srcValue.Elem()
	if !srcElem.Type().AssignableTo(dstElem.Type()) {
		return fmt.Errorf("direct stream type mismatch: %s -> %s", srcElem.Type(), dstElem.Type())
	}
	dstElem.Set(srcElem)
	return nil
}
