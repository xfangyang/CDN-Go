// M0-04：按 proto descriptor 修正 JSON 的 64 位类型。 / Correct JSON int64 types using proto descriptors.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(input io.Reader, output io.Writer) error {
	data, err := io.ReadAll(input)
	if err != nil {
		return fmt.Errorf("read generator request: %w", err)
	}
	var request pluginpb.CodeGeneratorRequest
	if err = proto.Unmarshal(data, &request); err != nil {
		return fmt.Errorf("decode generator request: %w", err)
	}
	command := exec.Command("protoc-gen-typescript-http")
	command.Stdin = bytes.NewReader(data)
	command.Stderr = os.Stderr
	generated, err := command.Output()
	if err != nil {
		return fmt.Errorf("run upstream TypeScript generator: %w", err)
	}
	var response pluginpb.CodeGeneratorResponse
	if err = proto.Unmarshal(generated, &response); err != nil {
		return fmt.Errorf("decode generator response: %w", err)
	}
	if response.GetError() == "" {
		if err = adapt(&request, &response); err != nil {
			return err
		}
	}
	encoded, err := proto.Marshal(&response)
	if err != nil {
		return fmt.Errorf("encode generator response: %w", err)
	}
	_, err = output.Write(encoded)
	return err
}

// adapt 只修改 descriptor 指定字段，不重写所有 number。 / Only descriptor-selected fields are rewritten.
func adapt(request *pluginpb.CodeGeneratorRequest, response *pluginpb.CodeGeneratorResponse) error {
	registry, err := protodesc.NewFiles(&descriptorpb.FileDescriptorSet{File: request.GetProtoFile()})
	if err != nil {
		return fmt.Errorf("read descriptors: %w", err)
	}
	for _, file := range response.GetFile() {
		pkg := strings.ReplaceAll(strings.TrimSuffix(path.Dir(file.GetName()), "."), "/", ".")
		messages, wrappers, err := reachableMessages(request, registry, protoreflect.FullName(pkg))
		if err != nil {
			return err
		}
		seen := make(map[string]bool)
		lines := strings.Split(file.GetContent(), "\n")
		var current protoreflect.MessageDescriptor
		var remaining map[string]protoreflect.FieldDescriptor
		for i, line := range lines {
			if name, ok := strings.CutPrefix(line, "export type "); ok && strings.HasSuffix(name, " = {") {
				current = messages[strings.TrimSuffix(name, " = {")]
				seen[strings.TrimSuffix(name, " = {")] = true
				remaining = integerFields(current)
				continue
			}
			if line == "};" && current != nil {
				if len(remaining) != 0 {
					return fmt.Errorf("unrecognized TypeScript fields in %s", current.FullName())
				}
				current = nil
			}
			if current == nil {
				continue
			}
			for name, field := range remaining {
				trimmed := strings.TrimSpace(line)
				prefix, oldType, ok := strings.Cut(trimmed, ": ")
				if !ok || strings.TrimSuffix(prefix, "?") != name {
					continue
				}
				oldReference, newReference := "number", "string"
				if field.IsMap() {
					oldReference, newReference = "{ [key: string]: number }", "{ [key: string]: string }"
				} else if field.IsList() {
					oldReference, newReference = "number[]", "string[]"
				}
				switch oldType {
				case oldReference + ";", oldReference + " | undefined;", "undefined | " + oldReference + ";":
					lines[i] = strings.TrimSuffix(line, oldType) + strings.Replace(oldType, oldReference, newReference, 1)
				default:
					return fmt.Errorf("unexpected generated type for %s: %s", field.FullName(), oldType)
				}
				delete(remaining, name)
			}
		}
		for name, descriptor := range messages {
			if len(integerFields(descriptor)) > 0 && !seen[name] {
				return fmt.Errorf("missing generated 64-bit message %s", descriptor.FullName())
			}
		}
		// 包装类型同样遵循 protojson。 / Well-known integer wrappers also follow protojson.
		for name := range wrappers {
			old := "type wellKnown" + name + " = null | number;"
			found := false
			for i, line := range lines {
				if line == old {
					lines[i] = "type wellKnown" + name + " = null | string;"
					found = true
				}
			}
			if !found {
				return fmt.Errorf("missing generated wrapper %s", name)
			}
		}
		file.Content = proto.String(strings.Join(lines, "\n"))
	}
	return nil
}

// 只检查实际生成入口可达的类型。 / Check only types reachable from generated entry files.
func reachableMessages(request *pluginpb.CodeGeneratorRequest, registry *protoregistry.Files, pkg protoreflect.FullName) (map[string]protoreflect.MessageDescriptor, map[string]bool, error) {
	result := make(map[string]protoreflect.MessageDescriptor)
	wrappers := make(map[string]bool)
	visited := make(map[protoreflect.FullName]bool)
	var visit func(protoreflect.MessageDescriptor)
	visit = func(message protoreflect.MessageDescriptor) {
		if message == nil || visited[message.FullName()] || message.IsMapEntry() {
			return
		}
		visited[message.FullName()] = true
		if strings.HasPrefix(string(message.FullName()), "google.protobuf.") {
			if message.Name() == "Int64Value" || message.Name() == "UInt64Value" {
				wrappers[string(message.Name())] = true
			}
			return
		}
		name := strings.TrimPrefix(string(message.FullName()), string(message.ParentFile().Package())+".")
		name = strings.ReplaceAll(name, ".", "_")
		if message.ParentFile().Package() != pkg {
			name = strings.ReplaceAll(string(message.ParentFile().Package()), ".", "") + "_" + name
		}
		result[name] = message
		for i := 0; i < message.Fields().Len(); i++ {
			field := message.Fields().Get(i)
			if field.IsMap() {
				visit(field.MapValue().Message())
			} else {
				visit(field.Message())
			}
		}
		for i := 0; i < message.Messages().Len(); i++ {
			visit(message.Messages().Get(i))
		}
	}
	for _, filename := range request.GetFileToGenerate() {
		file, err := registry.FindFileByPath(filename)
		if err != nil {
			return nil, nil, err
		}
		if file.Package() != pkg {
			continue
		}
		for i := 0; i < file.Messages().Len(); i++ {
			visit(file.Messages().Get(i))
		}
		for i := 0; i < file.Services().Len(); i++ {
			methods := file.Services().Get(i).Methods()
			for j := 0; j < methods.Len(); j++ {
				visit(methods.Get(j).Input())
				visit(methods.Get(j).Output())
			}
		}
	}
	return result, wrappers, nil
}

func integerFields(message protoreflect.MessageDescriptor) map[string]protoreflect.FieldDescriptor {
	result := make(map[string]protoreflect.FieldDescriptor)
	if message == nil {
		return result
	}
	for i := 0; i < message.Fields().Len(); i++ {
		field := message.Fields().Get(i)
		kind := field.Kind()
		if field.IsMap() {
			kind = field.MapValue().Kind()
		}
		switch kind {
		case protoreflect.Int64Kind, protoreflect.Uint64Kind, protoreflect.Sint64Kind, protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind:
			result[field.JSONName()] = field
		}
	}
	return result
}
