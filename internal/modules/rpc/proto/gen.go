//go:build ignore

// 本程序用于在没有安装 protoc 的机器上重新生成 task.pb.go:
//
//	go run ./internal/modules/rpc/proto/gen.go
//
// 它在代码里构造与 task.proto 等价的文件描述符, 再调用 protoc-gen-go 的生成逻辑。
// 修改 task.proto 后必须同步修改这里的描述符。如果机器上有 protoc, 也可以直接使用:
//
//	protoc --go_out=. --go_opt=paths=source_relative \
//	       --go-grpc_out=. --go-grpc_opt=paths=source_relative task.proto
//
// task_grpc.pb.go 是按照 protoc-gen-go-grpc 的输出风格手写维护的(服务只有一个 Run 方法)。
package main

import (
	"fmt"
	"os"
	"path/filepath"

	gengo "google.golang.org/protobuf/cmd/protoc-gen-go/internal_gengo"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func field(name string, num int32, typ descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{
		Name:     proto.String(name),
		JsonName: proto.String(name),
		Number:   proto.Int32(num),
		Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:     typ.Enum(),
	}
}

func main() {
	str := descriptorpb.FieldDescriptorProto_TYPE_STRING
	fd := &descriptorpb.FileDescriptorProto{
		Name:    proto.String("task.proto"),
		Package: proto.String("rpc"),
		Syntax:  proto.String("proto3"),
		Options: &descriptorpb.FileOptions{
			GoPackage: proto.String("github.com/up9cloud/gocron2/internal/modules/rpc/proto;rpc"),
		},
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("TaskRequest"),
				Field: []*descriptorpb.FieldDescriptorProto{
					field("command", 2, str),
					field("timeout", 3, descriptorpb.FieldDescriptorProto_TYPE_INT32),
					field("id", 4, descriptorpb.FieldDescriptorProto_TYPE_INT64),
				},
			},
			{
				Name: proto.String("TaskResponse"),
				Field: []*descriptorpb.FieldDescriptorProto{
					field("output", 1, str),
					field("error", 2, str),
				},
			},
			{
				Name: proto.String("TaskChunk"),
				Field: []*descriptorpb.FieldDescriptorProto{
					field("output", 1, str),
					field("error", 2, str),
					field("done", 3, descriptorpb.FieldDescriptorProto_TYPE_BOOL),
				},
			},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("Task"),
			Method: []*descriptorpb.MethodDescriptorProto{
				{
					Name:       proto.String("Run"),
					InputType:  proto.String(".rpc.TaskRequest"),
					OutputType: proto.String(".rpc.TaskResponse"),
				},
				{
					Name:            proto.String("RunStream"),
					InputType:       proto.String(".rpc.TaskRequest"),
					OutputType:      proto.String(".rpc.TaskChunk"),
					ServerStreaming: proto.Bool(true),
				},
			},
		}},
	}

	req := &pluginpb.CodeGeneratorRequest{
		FileToGenerate: []string{"task.proto"},
		Parameter:      proto.String("paths=source_relative"),
		ProtoFile:      []*descriptorpb.FileDescriptorProto{fd},
	}
	gen, err := protogen.Options{}.New(req)
	if err != nil {
		panic(err)
	}
	for _, f := range gen.Files {
		if f.Generate {
			gengo.GenerateFile(gen, f)
		}
	}
	resp := gen.Response()
	if resp.Error != nil {
		panic(*resp.Error)
	}
	dir := filepath.Join("internal", "modules", "rpc", "proto")
	for _, f := range resp.File {
		path := filepath.Join(dir, f.GetName())
		if err := os.WriteFile(path, []byte(f.GetContent()), 0o644); err != nil {
			panic(err)
		}
		fmt.Println("generated", path)
	}
}
