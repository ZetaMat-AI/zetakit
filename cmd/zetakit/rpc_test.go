package main

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/types/pluginpb"
)

func TestDescribeRPC(t *testing.T) {
	const fixture = `
	file_to_generate: "inventory.proto"
	proto_file: {
		name: "inventory.proto"
		package: "inventory.v1"
		syntax: "proto3"
		options: { go_package: "example.com/shop/gen/go/inventory/v1" }
		message_type: {
			name: "Item"
			field: { name: "product_id" number: 1 type: TYPE_STRING }
			field: { name: "count" number: 2 type: TYPE_UINT64 }
		}
		message_type: {
			name: "Batch"
			field: { name: "ids" number: 1 type: TYPE_STRING label: LABEL_REPEATED }
			field: { name: "items" number: 2 type: TYPE_MESSAGE type_name: ".inventory.v1.Item" label: LABEL_REPEATED }
		}
		service: {
			name: "InventoryService"
			method: { name: "Get" input_type: ".inventory.v1.Item" output_type: ".inventory.v1.Item" }
			method: { name: "List" input_type: ".inventory.v1.Item" output_type: ".inventory.v1.Batch" }
			method: { name: "PutAll" input_type: ".inventory.v1.Batch" output_type: ".inventory.v1.Item" }
			method: { name: "Watch" input_type: ".inventory.v1.Item" output_type: ".inventory.v1.Item" server_streaming: true }
			method: { name: "Upload" input_type: ".inventory.v1.Item" output_type: ".inventory.v1.Item" client_streaming: true }
			method: { name: "Sync" input_type: ".inventory.v1.Item" output_type: ".inventory.v1.Item" client_streaming: true server_streaming: true }
		}
	}`
	req := new(pluginpb.CodeGeneratorRequest)
	if err := prototext.Unmarshal([]byte(fixture), req); err != nil {
		t.Fatal(err)
	}
	plugin, err := (protogen.Options{}).New(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, rpc := range plugin.Files[0].Services[0].Methods {
		t.Run(rpc.GoName, func(t *testing.T) {
			spec, simple := describe("example.com/shop", "inventory", rpc)
			if spec.Name != rpc.GoName || simple != (rpc.GoName == "Get" || rpc.GoName == "List" || rpc.GoName == "PutAll") {
				t.Fatalf("unexpected RPC classification: %+v simple=%v", spec, simple)
			}
			if !simple {
				return
			}
			want := []field{
				{Name: "ProductID", Wire: "ProductId", Type: "string"},
				{Name: "Count", Wire: "Count", Type: "uint64"},
			}
			if rpc.GoName == "PutAll" {
				if len(spec.In) != 2 || spec.In[0].Type != "[]string" || spec.In[1].Type != "[]Item" ||
					!spec.HasInputItems() || !slices.Equal(spec.In[1].Item.Fields, want) {
					t.Fatalf("unexpected request mapping: %+v", spec)
				}
			} else if rpc.GoName == "List" {
				if len(spec.Out) != 2 || spec.Out[0].Type != "[]string" || spec.Out[1].Type != "[]Item" ||
					spec.Out[1].Item == nil || !slices.Equal(spec.Out[1].Item.Fields, want) {
					t.Fatalf("unexpected list mapping: %+v", spec)
				}
			} else if !slices.Equal(spec.In, want) || !slices.Equal(spec.Out, want) {
				t.Fatalf("unexpected scalar mapping: %+v", spec)
			}
			if err := newItemNames(plugin.Files[0].Services[0], false).declare(spec); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"adapter", "port"} {
				body, err := renderFile("templates/client/"+name+".go.tmpl", service{Module: "example.com/shop", Caller: "order", Target: "inventory", Title: "Inventory", Methods: []method{spec}})
				if err != nil {
					t.Fatal(err)
				}
				if rpc.GoName == "PutAll" {
					text := strings.Join(strings.Fields(string(body)), " ")
					want := "Items []InventoryItem"
					if name == "adapter" {
						want = "req.Items[i] = &v1.Item{ ProductId: item.ProductID,"
					}
					if !strings.Contains(text, want) {
						t.Fatalf("missing %q in %s", want, text)
					}
				}
			}
		})
	}
}
