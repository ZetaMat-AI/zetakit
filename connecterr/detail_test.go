package connecterr_test

import (
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/genproto/googleapis/rpc/errdetails"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/connecterr"
)

const (
	testDomain = "directory.example"
	testCode   = "USER_NOT_FOUND"
)

func TestErrorInfoRoundTrip(t *testing.T) {
	allowed := map[string]apperr.Kind{testCode: apperr.NotFound}
	mapper := connecterr.NewMapper(testDomain, allowed)
	delete(allowed, testCode)
	missing := apperr.New(apperr.NotFound, "user not found", apperr.WithCode(testCode))
	cause := errors.New("private")
	err := mapper.ToConnect(fmt.Errorf("lookup: %w", missing.Wrap(cause)))
	rpc, ok := errors.AsType[*connect.Error](err)
	if !ok || rpc.Code() != connect.CodeNotFound || rpc.Message() != "user not found" || !errors.Is(err, cause) || len(rpc.Details()) != 1 {
		t.Fatalf("wire error: %v", err)
	}
	msg, err := connectproto.UnmarshalErrorDetail(rpc.Details()[0])
	if err != nil {
		t.Fatal(err)
	}
	info := msg.(*errdetails.ErrorInfo)
	if info.GetDomain() != testDomain || info.GetReason() != testCode || len(info.GetMetadata()) != 0 {
		t.Fatalf("unexpected public info: %v", info)
	}
	remote := connect.NewError(connect.CodeNotFound, "private message").WithDetail(rpc.Details()[0]).WithRemote()
	got := mapper.FromConnect(fmt.Errorf("call: %w", remote))
	if !apperr.IsCode(got, testCode) || !errors.Is(got, remote) || got.Error() != "not found" {
		t.Fatalf("invalid translation: %v", got)
	}
	if apperr.IsCode(connecterr.FromConnect(remote), testCode) {
		t.Fatal("unconfigured mapper accepted detail")
	}
}

func TestRejectUntrustedDetails(t *testing.T) {
	mapper := connecterr.NewMapper(testDomain, map[string]apperr.Kind{testCode: apperr.NotFound})
	detail := func(domain, code string) *connect.ErrorDetail {
		d, err := connectproto.NewErrorDetail(&errdetails.ErrorInfo{Domain: domain, Reason: code, Metadata: map[string]string{"private": "secret"}})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	ok := detail(testDomain, testCode)
	for _, tc := range []struct {
		name    string
		status  connect.Code
		details []*connect.ErrorDetail
	}{
		{"missing", connect.CodeNotFound, nil},
		{"domain", connect.CodeNotFound, []*connect.ErrorDetail{detail("foreign.example", testCode)}},
		{"reason", connect.CodeNotFound, []*connect.ErrorDetail{detail(testDomain, "OTHER_CODE")}},
		{"status", connect.CodePermissionDenied, []*connect.ErrorDetail{ok}},
		{"duplicate", connect.CodeNotFound, []*connect.ErrorDetail{ok, ok}},
		{"malformed", connect.CodeNotFound, []*connect.ErrorDetail{{Type: ok.Type, Value: []byte{0xff}}}},
		{"other", connect.CodeNotFound, []*connect.ErrorDetail{{Type: "other.Detail", Value: ok.Value}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := connect.NewError(tc.status, "private").WithRemote()
			for _, d := range tc.details {
				rpc = rpc.WithDetail(d)
			}
			got := mapper.FromConnect(rpc)
			if apperr.IsCode(got, testCode) || !errors.Is(got, rpc) {
				t.Fatal("invalid detail trusted or cause lost")
			}
			out, _ := errors.AsType[*connect.Error](mapper.ToConnect(got))
			if out.Code() != tc.status || out.Message() == "private" || len(out.Details()) != 0 {
				t.Fatalf("unexpected public details %v", out)
			}
		})
	}
	remote := connect.NewError(connect.CodeNotFound, "private").WithDetail(ok).WithRemote()
	out, _ := errors.AsType[*connect.Error](mapper.ToConnect(mapper.FromConnect(remote)))
	if len(out.Details()) != 1 || out.Message() != "not found" {
		t.Fatal("lost safe detail")
	}
	msg, err := connectproto.UnmarshalErrorDetail(out.Details()[0])
	if err != nil || len(msg.(*errdetails.ErrorInfo).GetMetadata()) != 0 {
		t.Fatal("metadata leaked")
	}
}

func TestCodePublicationRequiresMatchingPolicy(t *testing.T) {
	allowed := map[string]apperr.Kind{
		testCode:           apperr.NotFound,
		"not public":       apperr.NotFound,
		"INTERNAL_FAILURE": apperr.Internal,
	}
	mapper := connecterr.NewMapper(testDomain, allowed)
	for _, tc := range []struct {
		name   string
		mapper connecterr.Mapper
		err    error
	}{
		{"uncoded", mapper, apperr.New(apperr.NotFound, "missing")},
		{"unregistered", mapper, apperr.New(apperr.NotFound, "missing", apperr.WithCode("OTHER_CODE"))},
		{"wrong kind", mapper, apperr.New(apperr.InvalidArgument, "invalid", apperr.WithCode(testCode))},
		{"invalid reason", mapper, apperr.New(apperr.NotFound, "missing", apperr.WithCode("not public"))},
		{"no domain", connecterr.NewMapper("", allowed), apperr.New(apperr.NotFound, "missing", apperr.WithCode(testCode))},
		{"private", mapper, apperr.New(apperr.Internal, "private", apperr.WithCode("INTERNAL_FAILURE"))},
		{"hidden cause", mapper, apperr.New(apperr.NotFound, "missing").Wrap(apperr.New(apperr.NotFound, "private", apperr.WithCode(testCode)))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, ok := errors.AsType[*connect.Error](tc.mapper.ToConnect(tc.err))
			if !ok || out.Message() == "private" || len(out.Details()) != 0 {
				t.Fatal("unexpected public detail or message")
			}
		})
	}
}
