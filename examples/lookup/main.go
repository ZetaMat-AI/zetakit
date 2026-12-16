// Command lookup demonstrates a local Connect call with no network or code generation.
package main

import (
	"context"
	"fmt"
	"log"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/ZetaMat-AI/zetakit/apperr"
	"github.com/ZetaMat-AI/zetakit/connectclient"
	"github.com/ZetaMat-AI/zetakit/connecterr"
)

const userNotFound = "USER_NOT_FOUND"

var mapper = connecterr.NewMapper("directory.example", map[string]apperr.Kind{
	userNotFound: apperr.NotFound,
})

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	// In a service, use the generated registration function and client instead.
	server := connect.NewServer(mapper.Interceptor())
	spec := connect.Spec{Procedure: "/example.v1.Directory/Lookup"}
	server.Register(connect.Method{Spec: spec, Handler: lookup})
	client, err := connectclient.NewInProcess(server)
	if err != nil {
		return err
	}
	call := func(ctx context.Context, req *wrapperspb.StringValue) (*wrapperspb.StringValue, error) {
		var res wrapperspb.StringValue
		if err := client.Connect.CallUnary(ctx, spec, req, &res); err != nil {
			return nil, err
		}
		return &res, nil
	}

	for _, id := range []string{"42", "99"} {
		res, err := connectclient.Unary(ctx, call, wrapperspb.String(id))
		if err != nil {
			appErr := mapper.FromConnect(err)
			if !apperr.IsCode(appErr, userNotFound) {
				return appErr
			}
			kind, message := apperr.Classify(appErr)
			fmt.Println(id, kind, userNotFound, message)
			continue
		}
		fmt.Println(id, res.GetValue())
	}
	return nil
}

func lookup(_ context.Context, _ connect.Spec, stream connect.ServerStream) error {
	var id wrapperspb.StringValue
	if err := stream.Receive(&id); err != nil {
		return err
	}
	if id.GetValue() != "42" {
		return apperr.New(apperr.NotFound, "user not found", apperr.WithCode(userNotFound))
	}
	return stream.Send(wrapperspb.String("Ada"))
}
