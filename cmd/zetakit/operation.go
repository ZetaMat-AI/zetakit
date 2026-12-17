package main

import (
	"fmt"
	"strings"
	"unicode"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

type operation struct {
	method
	Package, Receiver string
	Access            accessRule
}

type accessRule struct {
	Kind, Audience string
	Codes          []string
	Rules          []accessRule
	SkipService    bool
}

type annotation struct {
	present bool
	kind    string
	access  accessRule
}

// protogen links the project's option descriptors, so the CLI doesn't import
// generated code from a particular application.
func extension(opts protoreflect.Message, name protoreflect.FullName) protoreflect.Message {
	var msg protoreflect.Message
	opts.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.FullName() != name {
			return true
		}
		if fd.Kind() == protoreflect.MessageKind && !fd.IsList() {
			msg = v.Message()
		}
		return false
	})
	return msg
}

func readServiceGrants(opts *descriptorpb.ServiceOptions) ([]accessRule, error) {
	var grants accessRule
	var err error
	opts.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.FullName() != "zetakit.v1.allow" {
			return true
		}
		if fd.Kind() != protoreflect.MessageKind || !fd.IsList() {
			err = fmt.Errorf("expected repeated service rules")
			return false
		}
		err = grants.readRules(v.List())
		return false
	})
	if err != nil {
		return nil, fmt.Errorf("invalid service allow: %w", err)
	}
	for _, rule := range grants.Rules {
		if len(rule.Codes) == 0 {
			return nil, fmt.Errorf("service allow for %q requires has, any or all", rule.Audience)
		}
	}
	return grants.Rules, nil
}

func readAnnotation(opts *descriptorpb.MethodOptions) (annotation, error) {
	msg := extension(opts.ProtoReflect(), "zetakit.v1.method")
	if msg == nil {
		return annotation{}, nil
	}
	a := annotation{present: true}
	fields := msg.Descriptor().Fields()
	op := fields.ByName("operation")
	perm := fields.ByName("permission")
	if op == nil || op.Kind() != protoreflect.EnumKind || op.IsList() || perm == nil || perm.Kind() != protoreflect.MessageKind || perm.IsList() {
		return a, fmt.Errorf("update zetakit/v1/options.proto to the nested permission schema")
	}
	if item := op.Enum().Values().ByNumber(msg.Get(op).Enum()); item != nil {
		a.kind = string(item.Name())
	}
	if !msg.Has(perm) {
		return a, fmt.Errorf("permission is required")
	}
	rule, err := readAccess(msg.Get(perm).Message(), false)
	a.access = rule
	return a, err
}

func validName(name string) bool {
	return name != "" && strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0
}

func readAccess(msg protoreflect.Message, scoped bool) (accessRule, error) {
	var rule accessRule
	var err error
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch fd.Name() {
		case "inherit":
			if scoped || fd.Kind() != protoreflect.BoolKind || fd.IsList() || !fd.HasPresence() {
				err = fmt.Errorf("inherit must be an optional boolean on permission")
				return false
			}
			rule.SkipService = !v.Bool()
			return true
		case "audience":
			if fd.Kind() != protoreflect.StringKind || fd.IsList() || !validName(v.String()) {
				err = fmt.Errorf("audience must be non-empty without whitespace")
				return false
			}
			rule.Audience = v.String()
			return true
		}
		if rule.Kind != "" {
			err = fmt.Errorf("permission modes are mutually exclusive")
			return false
		}
		rule.Kind = string(fd.Name())
		err = rule.decode(fd, v, scoped)
		return err == nil
	})
	if err != nil {
		return rule, err
	}
	if scoped && rule.Audience == "" {
		return rule, fmt.Errorf("a rule requires a non-empty audience without whitespace")
	}
	if rule.Kind == "" {
		return rule, fmt.Errorf("choose a permission mode")
	}
	if scoped || rule.Audience == "" {
		return rule, nil
	}
	if rule.Kind == "rules" || rule.Kind == "public" {
		return rule, fmt.Errorf("audience cannot be combined with %s", rule.Kind)
	}
	// Resolve shorthand here so both forms generate the same policies and tests.
	scopedRule := accessRule{Audience: rule.Audience, Kind: rule.Kind, Codes: rule.Codes}
	return accessRule{Kind: "rules", Rules: []accessRule{scopedRule}, SkipService: rule.SkipService}, nil
}

func (r *accessRule) decode(fd protoreflect.FieldDescriptor, v protoreflect.Value, scoped bool) error {
	switch r.Kind {
	case "authenticated", "public":
		if scoped && r.Kind == "public" {
			return fmt.Errorf("public access cannot be audience-specific")
		}
		if fd.Kind() != protoreflect.BoolKind || fd.IsList() || !v.Bool() {
			return fmt.Errorf("%s must be true", r.Kind)
		}
		return nil
	case "rules":
		if scoped || fd.Kind() != protoreflect.MessageKind || !fd.IsList() {
			return fmt.Errorf("invalid audience rules")
		}
		return r.readRules(v.List())
	case "has":
		if fd.Kind() != protoreflect.StringKind || fd.IsList() {
			return fmt.Errorf("expected a permission string")
		}
		r.Codes = []string{v.String()}
	case "any", "all":
		if fd.Kind() != protoreflect.StringKind || !fd.IsList() {
			return fmt.Errorf("expected a permission list")
		}
		list := v.List()
		for i := 0; i < list.Len(); i++ {
			r.Codes = append(r.Codes, list.Get(i).String())
		}
	default:
		return fmt.Errorf("unsupported permission mode %s", r.Kind)
	}
	seen := map[string]bool{}
	for _, code := range r.Codes {
		if !validName(code) {
			return fmt.Errorf("invalid permission code")
		}
		if seen[code] {
			return fmt.Errorf("duplicate permission code %q", code)
		}
		seen[code] = true
	}
	return nil
}

func (r *accessRule) readRules(list protoreflect.List) error {
	seen := map[string]bool{}
	for i := 0; i < list.Len(); i++ {
		rule, err := readAccess(list.Get(i).Message(), true)
		if err != nil {
			return err
		}
		if seen[rule.Audience] {
			return fmt.Errorf("duplicate audience %q", rule.Audience)
		}
		seen[rule.Audience] = true
		r.Rules = append(r.Rules, rule)
	}
	return nil
}

func operations(module, name string, svc *protogen.Service, opts []*descriptorpb.MethodDescriptorProto) ([]operation, error) {
	annotations := make([]annotation, len(opts))
	enabled := false
	for i, rpc := range opts {
		a, err := readAnnotation(rpc.GetOptions())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", svc.Methods[i].Desc.FullName(), err)
		}
		annotations[i] = a
		enabled = enabled || annotations[i].present
	}
	if !enabled {
		return nil, nil
	}
	if svc.GoName != title(name)+"Service" {
		return nil, fmt.Errorf("%s: annotations require %sService", svc.Desc.FullName(), title(name))
	}
	items := newItemNames(svc, true)
	var ops []operation
	for i, rpc := range svc.Methods {
		a := annotations[i]
		spec, ok := describe(module, name, rpc)
		if !ok {
			return nil, fmt.Errorf("%s: annotated methods require local unary RPCs with scalar fields or response lists of scalars or flat local messages", rpc.Desc.FullName())
		}
		if err := items.declare(spec); err != nil {
			return nil, err
		}
		op := operation{method: spec, Access: a.access}
		switch a.kind {
		case "COMMAND":
			op.Package, op.Receiver = "command", "commands"
		case "QUERY":
			op.Package, op.Receiver = "query", "queries"
		default:
			return nil, fmt.Errorf("%s: specify (zetakit.v1.method) with operation COMMAND or QUERY on every RPC", rpc.Desc.FullName())
		}
		op.Port = inboundPort(op.Name)
		ops = append(ops, op)
	}
	return ops, nil
}

func inboundPort(name string) string {
	switch name {
	case "Get", "Put":
		return name + "ter"
	case "Create":
		return "Creator"
	case "Update", "Delete":
		return name + "r"
	default:
		return name + "Port"
	}
}
