package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	"google.golang.org/protobuf/types/pluginpb"
)

// M0-04 / 6.2(6)：所有 64 位形态保持字符串，32 位和浮点不变。 / Preserve all int64 shapes as strings and other numbers unchanged.
func TestAdaptJSONIntegerTypes(t *testing.T) {
	kinds := []descriptorpb.FieldDescriptorProto_Type{
		descriptorpb.FieldDescriptorProto_TYPE_INT64,
		descriptorpb.FieldDescriptorProto_TYPE_UINT64,
		descriptorpb.FieldDescriptorProto_TYPE_SINT64,
		descriptorpb.FieldDescriptorProto_TYPE_FIXED64,
		descriptorpb.FieldDescriptorProto_TYPE_SFIXED64,
		descriptorpb.FieldDescriptorProto_TYPE_INT32,
		descriptorpb.FieldDescriptorProto_TYPE_UINT32,
		descriptorpb.FieldDescriptorProto_TYPE_SINT32,
		descriptorpb.FieldDescriptorProto_TYPE_FIXED32,
		descriptorpb.FieldDescriptorProto_TYPE_SFIXED32,
		descriptorpb.FieldDescriptorProto_TYPE_FLOAT,
		descriptorpb.FieldDescriptorProto_TYPE_DOUBLE,
	}
	for index, kind := range kinds {
		t.Run(kind.String(), func(t *testing.T) {
			request := fixtureRequest(kind)
			before := proto.Clone(request)
			content := "export type Response = {\n" +
				"  total: number | undefined;\n" +
				"  values: number[] | undefined;\n" +
				"  amounts: { [key: string]: number } | undefined;\n" +
				"};\n" +
				"export type Response_Nested = {\n  total: number | undefined;\n};\n" +
				"const untouched = 123; // number stays number\n"
			response := fixtureResponse(content)
			if err := adapt(request, response); err != nil {
				t.Fatal(err)
			}
			want := content
			if index < 5 {
				want = strings.ReplaceAll(want, ": number", ": string")
			}
			if got := response.File[0].GetContent(); got != want {
				t.Fatalf("generated types mismatch:\n%s\nwant:\n%s", got, want)
			}
			if !proto.Equal(request, before) {
				t.Fatal("adapter modified the source descriptors")
			}
		})
	}
}

func TestAdaptOptionalAndWellKnownTypes(t *testing.T) {
	request := fixtureRequest(descriptorpb.FieldDescriptorProto_TYPE_UINT64)
	request.ProtoFile[0].MessageType[0].NestedType = request.ProtoFile[0].MessageType[0].NestedType[1:]
	request.ProtoFile[0].Dependency = []string{"google/protobuf/wrappers.proto"}
	for i, name := range []string{"Int64Value", "UInt64Value"} {
		field := fixtureField("wrapper"+name, int32(4+i), descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
		field.TypeName = proto.String(".google.protobuf." + name)
		request.ProtoFile[0].MessageType[0].Field = append(request.ProtoFile[0].MessageType[0].Field, field)
	}
	request.ProtoFile = append(request.ProtoFile, protodesc.ToFileDescriptorProto(wrapperspb.File_google_protobuf_wrappers_proto))
	response := fixtureResponse("export type Response = {\n  total?: number;\n  values?: number[];\n  amounts?: { [key: string]: number };\n};\ntype wellKnownInt64Value = null | number;\ntype wellKnownUInt64Value = null | number;\ntype wellKnownUInt32Value = null | number;\n")
	if err := adapt(request, response); err != nil {
		t.Fatal(err)
	}
	got := response.File[0].GetContent()
	for _, want := range []string{"total?: string;", "values?: string[];", "amounts?: { [key: string]: string };", "wellKnownInt64Value = null | string;", "wellKnownUInt64Value = null | string;", "wellKnownUInt32Value = null | number;"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}

func TestAdaptRejectsUnexpectedUpstreamOutput(t *testing.T) {
	for _, content := range []string{
		"export type Response = {\n};\n",
		"export type Response = {\n  total: bigint;\n};\n",
	} {
		if err := adapt(fixtureRequest(descriptorpb.FieldDescriptorProto_TYPE_UINT64), fixtureResponse(content)); err == nil {
			t.Fatalf("accepted incompatible generator output: %s", content)
		}
	}
}

func TestAdaptSeparatesSameNamedFields(t *testing.T) {
	request := fixtureRequest(descriptorpb.FieldDescriptorProto_TYPE_UINT64)
	request.ProtoFile[0].MessageType = append(request.ProtoFile[0].MessageType, &descriptorpb.DescriptorProto{
		Name: proto.String("Legacy"), Field: []*descriptorpb.FieldDescriptorProto{fixtureField("total", 1, descriptorpb.FieldDescriptorProto_TYPE_UINT32)},
	})
	request.ProtoFile[0].MessageType = request.ProtoFile[0].MessageType[1:]
	response := fixtureResponse("export type Legacy = {\n  total: number | undefined;\n};\n")
	if err := adapt(request, response); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(response.File[0].GetContent(), "total: number") {
		t.Fatal("rewrote a same-named 32-bit field")
	}
}

func fixtureRequest(kind descriptorpb.FieldDescriptorProto_Type) *pluginpb.CodeGeneratorRequest {
	values := fixtureField("values", 2, kind)
	values.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	amounts := fixtureField("amounts", 3, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
	amounts.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
	amounts.TypeName = proto.String(".sample.v1.Response.AmountsEntry")
	return &pluginpb.CodeGeneratorRequest{FileToGenerate: []string{"sample.proto"}, ProtoFile: []*descriptorpb.FileDescriptorProto{{
		Name: proto.String("sample.proto"), Package: proto.String("sample.v1"), Syntax: proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name:  proto.String("Response"),
			Field: []*descriptorpb.FieldDescriptorProto{fixtureField("total", 1, kind), values, amounts},
			NestedType: []*descriptorpb.DescriptorProto{
				{Name: proto.String("Nested"), Field: []*descriptorpb.FieldDescriptorProto{fixtureField("total", 1, kind)}},
				{Name: proto.String("AmountsEntry"), Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)}, Field: []*descriptorpb.FieldDescriptorProto{
					fixtureField("key", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING), fixtureField("value", 2, kind),
				}},
			},
		}},
	}}}
}

func fixtureField(name string, number int32, kind descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{Name: proto.String(name), JsonName: proto.String(name), Number: proto.Int32(number), Type: kind.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()}
}

func fixtureResponse(content string) *pluginpb.CodeGeneratorResponse {
	return &pluginpb.CodeGeneratorResponse{File: []*pluginpb.CodeGeneratorResponse_File{{Name: proto.String("sample/v1/index.ts"), Content: proto.String(content)}}}
}

// 使用固定上游插件生成真实输出，覆盖命名和包装类型。 / Exercise the pinned upstream generator output.
func TestActualUpstreamGenerator(t *testing.T) {
	commandPath, err := exec.LookPath("protoc-gen-typescript-http")
	if err != nil {
		commandPath, err = filepath.Abs("../../../bin/protoc-gen-typescript-http")
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []descriptorpb.FieldDescriptorProto_Type{descriptorpb.FieldDescriptorProto_TYPE_INT64, descriptorpb.FieldDescriptorProto_TYPE_UINT64, descriptorpb.FieldDescriptorProto_TYPE_SINT64, descriptorpb.FieldDescriptorProto_TYPE_FIXED64, descriptorpb.FieldDescriptorProto_TYPE_SFIXED64} {
		request := fixtureRequest(kind)
		request.ProtoFile[0].MessageType[0].Field[0].JsonName = proto.String("totalCount")
		request.ProtoFile[0].Dependency = []string{"google/protobuf/wrappers.proto"}
		request.ProtoFile = append(request.ProtoFile, protodesc.ToFileDescriptorProto(wrapperspb.File_google_protobuf_wrappers_proto))
		for i, name := range []string{"Int64Value", "UInt64Value"} {
			field := fixtureField("wrapped"+name, int32(i+4), descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
			field.TypeName = proto.String(".google.protobuf." + name)
			request.ProtoFile[0].MessageType[0].Field = append(request.ProtoFile[0].MessageType[0].Field, field)
		}
		request.ProtoFile[0].MessageType[0].Field = append(request.ProtoFile[0].MessageType[0].Field, fixtureField("legacy", 6, descriptorpb.FieldDescriptorProto_TYPE_UINT32))
		// 生成 BFF 消息引用领域消息，验证跨包前缀。 / Verify cross-package BFF names.
		request.ProtoFile = append(request.ProtoFile, &descriptorpb.FileDescriptorProto{Name: proto.String("bff.proto"), Package: proto.String("admin.v1"), Syntax: proto.String("proto3"), Dependency: []string{"sample.proto"}, MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Envelope"), Field: []*descriptorpb.FieldDescriptorProto{{Name: proto.String("data"), JsonName: proto.String("data"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".sample.v1.Response")}}}}})
		request.FileToGenerate = []string{"bff.proto"}
		encoded, err := proto.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		command := exec.Command(commandPath)
		command.Stdin = bytes.NewReader(encoded)
		output, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		var response pluginpb.CodeGeneratorResponse
		if err = proto.Unmarshal(output, &response); err != nil {
			t.Fatal(err)
		}
		if response.GetError() != "" {
			t.Fatal(response.GetError())
		}
		if err = adapt(request, &response); err != nil {
			t.Fatal(err)
		}
		if len(response.File) != 1 {
			t.Fatal("expected one generated file")
		}
		content := response.File[0].GetContent()
		for _, want := range []string{"samplev1_Response_Nested", "totalCount: string | undefined", "values: string[] | undefined", "amounts: { [key: string]: string } | undefined", "legacy: number | undefined", "wellKnownInt64Value = null | string", "wellKnownUInt64Value = null | string"} {
			if !strings.Contains(content, want) {
				t.Errorf("missing actual output %q", want)
			}
		}
		response.File[0].Content = proto.String(strings.ReplaceAll(content, "export type", "export interface"))
		if err = adapt(request, &response); err == nil {
			t.Fatal("accepted missing message declarations")
		}
	}
}
