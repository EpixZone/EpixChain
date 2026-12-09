package types

import (
	context "context"
	fmt "fmt"
	io "io"
	math_bits "math/bits"

	grpc "google.golang.org/grpc"
	codes "google.golang.org/grpc/codes"
	status "google.golang.org/grpc/status"

	_ "google.golang.org/genproto/googleapis/api/annotations"

	grpc1 "github.com/cosmos/gogoproto/grpc"
	proto "github.com/cosmos/gogoproto/proto"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = proto.Marshal
	_ = fmt.Errorf
	_ = math_bits.Len64
)

// QueryGetBeaconRequest is the request type for the Query/GetBeacon RPC method.
type QueryGetBeaconRequest struct {
	Height uint64 `protobuf:"varint,1,opt,name=height,proto3" json:"height,omitempty"`
}

func (m *QueryGetBeaconRequest) Reset()         { *m = QueryGetBeaconRequest{} }
func (m *QueryGetBeaconRequest) String() string { return proto.CompactTextString(m) }
func (*QueryGetBeaconRequest) ProtoMessage()    {}

func (m *QueryGetBeaconRequest) GetHeight() uint64 {
	if m != nil {
		return m.Height
	}
	return 0
}

func (m *QueryGetBeaconRequest) Marshal() (dAtA []byte, err error) {
	size := m.Size()
	dAtA = make([]byte, size)
	n, err := m.MarshalToSizedBuffer(dAtA[:size])
	if err != nil {
		return nil, err
	}
	return dAtA[:n], nil
}

func (m *QueryGetBeaconRequest) MarshalTo(dAtA []byte) (int, error) {
	size := m.Size()
	return m.MarshalToSizedBuffer(dAtA[:size])
}

func (m *QueryGetBeaconRequest) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	i := len(dAtA)
	if m.Height != 0 {
		i = encodeVarintQuery(dAtA, i, m.Height)
		i--
		dAtA[i] = 0x8
	}
	return len(dAtA) - i, nil
}

func (m *QueryGetBeaconRequest) Size() (n int) {
	if m == nil {
		return 0
	}
	if m.Height != 0 {
		n += 1 + sovQuery(m.Height)
	}
	return n
}

func (m *QueryGetBeaconRequest) Unmarshal(dAtA []byte) error {
	l := len(dAtA)
	iNdEx := 0
	for iNdEx < l {
		preIndex := iNdEx
		var wire uint64
		for shift := uint(0); ; shift += 7 {
			if shift >= 64 {
				return fmt.Errorf("proto: integer overflow")
			}
			if iNdEx >= l {
				return io.ErrUnexpectedEOF
			}
			b := dAtA[iNdEx]
			iNdEx++
			wire |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
		fieldNum := int32(wire >> 3)
		wireType := int(wire & 0x7)
		if fieldNum <= 0 {
			return fmt.Errorf("proto: illegal tag %d (wire type %d)", fieldNum, wire)
		}
		switch fieldNum {
		case 1:
			if wireType != 0 {
				return fmt.Errorf("proto: wrong wireType = %d for field Height", wireType)
			}
			m.Height = 0
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return io.ErrUnexpectedEOF
				}
				b := dAtA[iNdEx]
				iNdEx++
				m.Height |= uint64(b&0x7F) << shift
				if b < 0x80 {
					break
				}
			}
		default:
			iNdEx = preIndex
			skippy, err := skipQuery(dAtA[iNdEx:])
			if err != nil {
				return err
			}
			if (skippy < 0) || (iNdEx+skippy) < 0 {
				return fmt.Errorf("proto: negative skip found during unmarshaling")
			}
			if iNdEx+skippy > l {
				return io.ErrUnexpectedEOF
			}
			iNdEx += skippy
		}
	}
	return nil
}

// QueryGetBeaconResponse is the response type for the Query/GetBeacon RPC method.
type QueryGetBeaconResponse struct {
	Beacon *RandomBeacon `protobuf:"bytes,1,opt,name=beacon,proto3" json:"beacon,omitempty"`
}

func (m *QueryGetBeaconResponse) Reset()         { *m = QueryGetBeaconResponse{} }
func (m *QueryGetBeaconResponse) String() string { return proto.CompactTextString(m) }
func (*QueryGetBeaconResponse) ProtoMessage()    {}

func (m *QueryGetBeaconResponse) GetBeacon() *RandomBeacon {
	if m != nil {
		return m.Beacon
	}
	return nil
}

func (m *QueryGetBeaconResponse) Marshal() (dAtA []byte, err error) {
	size := m.Size()
	dAtA = make([]byte, size)
	n, err := m.MarshalToSizedBuffer(dAtA[:size])
	if err != nil {
		return nil, err
	}
	return dAtA[:n], nil
}

func (m *QueryGetBeaconResponse) MarshalTo(dAtA []byte) (int, error) {
	size := m.Size()
	return m.MarshalToSizedBuffer(dAtA[:size])
}

func (m *QueryGetBeaconResponse) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	i := len(dAtA)
	if m.Beacon != nil {
		{
			size, err := m.Beacon.MarshalToSizedBuffer(dAtA[:i])
			if err != nil {
				return 0, err
			}
			i -= size
			i = encodeVarintQuery(dAtA, i, uint64(size))
		}
		i--
		dAtA[i] = 0xa
	}
	return len(dAtA) - i, nil
}

func (m *QueryGetBeaconResponse) Size() (n int) {
	if m == nil {
		return 0
	}
	if m.Beacon != nil {
		l := m.Beacon.Size()
		n += 1 + l + sovQuery(uint64(l))
	}
	return n
}

func (m *QueryGetBeaconResponse) Unmarshal(dAtA []byte) error {
	l := len(dAtA)
	iNdEx := 0
	for iNdEx < l {
		preIndex := iNdEx
		var wire uint64
		for shift := uint(0); ; shift += 7 {
			if shift >= 64 {
				return fmt.Errorf("proto: integer overflow")
			}
			if iNdEx >= l {
				return io.ErrUnexpectedEOF
			}
			b := dAtA[iNdEx]
			iNdEx++
			wire |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
		fieldNum := int32(wire >> 3)
		wireType := int(wire & 0x7)
		if fieldNum <= 0 {
			return fmt.Errorf("proto: illegal tag %d (wire type %d)", fieldNum, wire)
		}
		switch fieldNum {
		case 1:
			if wireType != 2 {
				return fmt.Errorf("proto: wrong wireType = %d for field Beacon", wireType)
			}
			var msglen int
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return io.ErrUnexpectedEOF
				}
				b := dAtA[iNdEx]
				iNdEx++
				msglen |= int(b&0x7F) << shift
				if b < 0x80 {
					break
				}
			}
			if msglen < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			postIndex := iNdEx + msglen
			if postIndex < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			if postIndex > l {
				return io.ErrUnexpectedEOF
			}
			if m.Beacon == nil {
				m.Beacon = &RandomBeacon{}
			}
			if err := m.Beacon.Unmarshal(dAtA[iNdEx:postIndex]); err != nil {
				return err
			}
			iNdEx = postIndex
		default:
			iNdEx = preIndex
			skippy, err := skipQuery(dAtA[iNdEx:])
			if err != nil {
				return err
			}
			if (skippy < 0) || (iNdEx+skippy) < 0 {
				return fmt.Errorf("proto: negative skip found during unmarshaling")
			}
			if iNdEx+skippy > l {
				return io.ErrUnexpectedEOF
			}
			iNdEx += skippy
		}
	}
	return nil
}

// QueryLatestBeaconRequest is the request type for the Query/LatestBeacon RPC method.
type QueryLatestBeaconRequest struct{}

func (m *QueryLatestBeaconRequest) Reset()         { *m = QueryLatestBeaconRequest{} }
func (m *QueryLatestBeaconRequest) String() string { return proto.CompactTextString(m) }
func (*QueryLatestBeaconRequest) ProtoMessage()    {}
func (m *QueryLatestBeaconRequest) Marshal() (dAtA []byte, err error) {
	return nil, nil
}

func (m *QueryLatestBeaconRequest) MarshalTo(dAtA []byte) (int, error) {
	return 0, nil
}

func (m *QueryLatestBeaconRequest) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	return len(dAtA), nil
}
func (m *QueryLatestBeaconRequest) Size() int                   { return 0 }
func (m *QueryLatestBeaconRequest) Unmarshal(dAtA []byte) error { return nil }

// QueryLatestBeaconResponse is the response type for the Query/LatestBeacon RPC method.
type QueryLatestBeaconResponse struct {
	Beacon *RandomBeacon `protobuf:"bytes,1,opt,name=beacon,proto3" json:"beacon,omitempty"`
}

func (m *QueryLatestBeaconResponse) Reset()         { *m = QueryLatestBeaconResponse{} }
func (m *QueryLatestBeaconResponse) String() string { return proto.CompactTextString(m) }
func (*QueryLatestBeaconResponse) ProtoMessage()    {}

func (m *QueryLatestBeaconResponse) GetBeacon() *RandomBeacon {
	if m != nil {
		return m.Beacon
	}
	return nil
}

func (m *QueryLatestBeaconResponse) Marshal() (dAtA []byte, err error) {
	size := m.Size()
	dAtA = make([]byte, size)
	n, err := m.MarshalToSizedBuffer(dAtA[:size])
	if err != nil {
		return nil, err
	}
	return dAtA[:n], nil
}

func (m *QueryLatestBeaconResponse) MarshalTo(dAtA []byte) (int, error) {
	size := m.Size()
	return m.MarshalToSizedBuffer(dAtA[:size])
}

func (m *QueryLatestBeaconResponse) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	i := len(dAtA)
	if m.Beacon != nil {
		{
			size, err := m.Beacon.MarshalToSizedBuffer(dAtA[:i])
			if err != nil {
				return 0, err
			}
			i -= size
			i = encodeVarintQuery(dAtA, i, uint64(size))
		}
		i--
		dAtA[i] = 0xa
	}
	return len(dAtA) - i, nil
}

func (m *QueryLatestBeaconResponse) Size() (n int) {
	if m == nil {
		return 0
	}
	if m.Beacon != nil {
		l := m.Beacon.Size()
		n += 1 + l + sovQuery(uint64(l))
	}
	return n
}

func (m *QueryLatestBeaconResponse) Unmarshal(dAtA []byte) error {
	l := len(dAtA)
	iNdEx := 0
	for iNdEx < l {
		preIndex := iNdEx
		var wire uint64
		for shift := uint(0); ; shift += 7 {
			if shift >= 64 {
				return fmt.Errorf("proto: integer overflow")
			}
			if iNdEx >= l {
				return io.ErrUnexpectedEOF
			}
			b := dAtA[iNdEx]
			iNdEx++
			wire |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
		fieldNum := int32(wire >> 3)
		wireType := int(wire & 0x7)
		if fieldNum <= 0 {
			return fmt.Errorf("proto: illegal tag %d (wire type %d)", fieldNum, wire)
		}
		switch fieldNum {
		case 1:
			if wireType != 2 {
				return fmt.Errorf("proto: wrong wireType = %d for field Beacon", wireType)
			}
			var msglen int
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return io.ErrUnexpectedEOF
				}
				b := dAtA[iNdEx]
				iNdEx++
				msglen |= int(b&0x7F) << shift
				if b < 0x80 {
					break
				}
			}
			if msglen < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			postIndex := iNdEx + msglen
			if postIndex < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			if postIndex > l {
				return io.ErrUnexpectedEOF
			}
			if m.Beacon == nil {
				m.Beacon = &RandomBeacon{}
			}
			if err := m.Beacon.Unmarshal(dAtA[iNdEx:postIndex]); err != nil {
				return err
			}
			iNdEx = postIndex
		default:
			iNdEx = preIndex
			skippy, err := skipQuery(dAtA[iNdEx:])
			if err != nil {
				return err
			}
			if (skippy < 0) || (iNdEx+skippy) < 0 {
				return fmt.Errorf("proto: negative skip found during unmarshaling")
			}
			if iNdEx+skippy > l {
				return io.ErrUnexpectedEOF
			}
			iNdEx += skippy
		}
	}
	return nil
}

// QueryParamsRequest is the request type for the Query/Params RPC method.
type QueryParamsRequest struct{}

func (m *QueryParamsRequest) Reset()         { *m = QueryParamsRequest{} }
func (m *QueryParamsRequest) String() string { return proto.CompactTextString(m) }
func (*QueryParamsRequest) ProtoMessage()    {}
func (m *QueryParamsRequest) Marshal() (dAtA []byte, err error) {
	return nil, nil
}

func (m *QueryParamsRequest) MarshalTo(dAtA []byte) (int, error) {
	return 0, nil
}

func (m *QueryParamsRequest) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	return len(dAtA), nil
}
func (m *QueryParamsRequest) Size() int                   { return 0 }
func (m *QueryParamsRequest) Unmarshal(dAtA []byte) error { return nil }

// QueryParamsResponse is the response type for the Query/Params RPC method.
type QueryParamsResponse struct {
	Params Params `protobuf:"bytes,1,opt,name=params,proto3" json:"params"`
}

func (m *QueryParamsResponse) Reset()         { *m = QueryParamsResponse{} }
func (m *QueryParamsResponse) String() string { return proto.CompactTextString(m) }
func (*QueryParamsResponse) ProtoMessage()    {}

func (m *QueryParamsResponse) GetParams() Params {
	if m != nil {
		return m.Params
	}
	return Params{}
}

func (m *QueryParamsResponse) Marshal() (dAtA []byte, err error) {
	size := m.Size()
	dAtA = make([]byte, size)
	n, err := m.MarshalToSizedBuffer(dAtA[:size])
	if err != nil {
		return nil, err
	}
	return dAtA[:n], nil
}

func (m *QueryParamsResponse) MarshalTo(dAtA []byte) (int, error) {
	size := m.Size()
	return m.MarshalToSizedBuffer(dAtA[:size])
}

func (m *QueryParamsResponse) MarshalToSizedBuffer(dAtA []byte) (int, error) {
	i := len(dAtA)
	{
		size, err := m.Params.MarshalToSizedBuffer(dAtA[:i])
		if err != nil {
			return 0, err
		}
		i -= size
		i = encodeVarintQuery(dAtA, i, uint64(size))
	}
	i--
	dAtA[i] = 0xa
	return len(dAtA) - i, nil
}

func (m *QueryParamsResponse) Size() (n int) {
	if m == nil {
		return 0
	}
	l := m.Params.Size()
	n += 1 + l + sovQuery(uint64(l))
	return n
}

func (m *QueryParamsResponse) Unmarshal(dAtA []byte) error {
	l := len(dAtA)
	iNdEx := 0
	for iNdEx < l {
		preIndex := iNdEx
		var wire uint64
		for shift := uint(0); ; shift += 7 {
			if shift >= 64 {
				return fmt.Errorf("proto: integer overflow")
			}
			if iNdEx >= l {
				return io.ErrUnexpectedEOF
			}
			b := dAtA[iNdEx]
			iNdEx++
			wire |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
		fieldNum := int32(wire >> 3)
		wireType := int(wire & 0x7)
		if fieldNum <= 0 {
			return fmt.Errorf("proto: illegal tag %d (wire type %d)", fieldNum, wire)
		}
		switch fieldNum {
		case 1:
			if wireType != 2 {
				return fmt.Errorf("proto: wrong wireType = %d for field Params", wireType)
			}
			var msglen int
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return io.ErrUnexpectedEOF
				}
				b := dAtA[iNdEx]
				iNdEx++
				msglen |= int(b&0x7F) << shift
				if b < 0x80 {
					break
				}
			}
			if msglen < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			postIndex := iNdEx + msglen
			if postIndex < 0 {
				return fmt.Errorf("proto: negative length found during unmarshaling")
			}
			if postIndex > l {
				return io.ErrUnexpectedEOF
			}
			if err := m.Params.Unmarshal(dAtA[iNdEx:postIndex]); err != nil {
				return err
			}
			iNdEx = postIndex
		default:
			iNdEx = preIndex
			skippy, err := skipQuery(dAtA[iNdEx:])
			if err != nil {
				return err
			}
			if (skippy < 0) || (iNdEx+skippy) < 0 {
				return fmt.Errorf("proto: negative skip found during unmarshaling")
			}
			if iNdEx+skippy > l {
				return io.ErrUnexpectedEOF
			}
			iNdEx += skippy
		}
	}
	return nil
}

// QueryServer defines the Query service.
type QueryServer interface {
	GetBeacon(context.Context, *QueryGetBeaconRequest) (*QueryGetBeaconResponse, error)
	LatestBeacon(context.Context, *QueryLatestBeaconRequest) (*QueryLatestBeaconResponse, error)
	Params(context.Context, *QueryParamsRequest) (*QueryParamsResponse, error)
}

// UnimplementedQueryServer can be embedded to have forward compatible implementations.
type UnimplementedQueryServer struct{}

func (*UnimplementedQueryServer) GetBeacon(ctx context.Context, req *QueryGetBeaconRequest) (*QueryGetBeaconResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method GetBeacon not implemented")
}

func (*UnimplementedQueryServer) LatestBeacon(ctx context.Context, req *QueryLatestBeaconRequest) (*QueryLatestBeaconResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method LatestBeacon not implemented")
}

func (*UnimplementedQueryServer) Params(ctx context.Context, req *QueryParamsRequest) (*QueryParamsResponse, error) {
	return nil, status.Errorf(codes.Unimplemented, "method Params not implemented")
}

func RegisterQueryServer(s grpc1.Server, srv QueryServer) {
	s.RegisterService(&_Query_serviceDesc, srv)
}

func _Query_GetBeacon_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryGetBeaconRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(QueryServer).GetBeacon(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: "/vrf.v1.Query/GetBeacon",
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(QueryServer).GetBeacon(ctx, req.(*QueryGetBeaconRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _Query_LatestBeacon_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryLatestBeaconRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(QueryServer).LatestBeacon(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: "/vrf.v1.Query/LatestBeacon",
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(QueryServer).LatestBeacon(ctx, req.(*QueryLatestBeaconRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func _Query_Params_Handler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryParamsRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(QueryServer).Params(ctx, in)
	}
	info := &grpc.UnaryServerInfo{
		Server:     srv,
		FullMethod: "/vrf.v1.Query/Params",
	}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(QueryServer).Params(ctx, req.(*QueryParamsRequest))
	}
	return interceptor(ctx, in, info, handler)
}

var (
	Query_serviceDesc  = _Query_serviceDesc
	_Query_serviceDesc = grpc.ServiceDesc{
		ServiceName: "vrf.v1.Query",
		HandlerType: (*QueryServer)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "GetBeacon",
				Handler:    _Query_GetBeacon_Handler,
			},
			{
				MethodName: "LatestBeacon",
				Handler:    _Query_LatestBeacon_Handler,
			},
			{
				MethodName: "Params",
				Handler:    _Query_Params_Handler,
			},
		},
		Streams:  []grpc.StreamDesc{},
		Metadata: "vrf/v1/query.proto",
	}
)

// QueryClient is the client API for the Query service.
type QueryClient interface {
	GetBeacon(ctx context.Context, in *QueryGetBeaconRequest, opts ...grpc.CallOption) (*QueryGetBeaconResponse, error)
	LatestBeacon(ctx context.Context, in *QueryLatestBeaconRequest, opts ...grpc.CallOption) (*QueryLatestBeaconResponse, error)
	Params(ctx context.Context, in *QueryParamsRequest, opts ...grpc.CallOption) (*QueryParamsResponse, error)
}

type queryClient struct {
	cc grpc1.ClientConn
}

func NewQueryClient(cc grpc1.ClientConn) QueryClient {
	return &queryClient{cc}
}

func (c *queryClient) GetBeacon(ctx context.Context, in *QueryGetBeaconRequest, opts ...grpc.CallOption) (*QueryGetBeaconResponse, error) {
	out := new(QueryGetBeaconResponse)
	err := c.cc.Invoke(ctx, "/vrf.v1.Query/GetBeacon", in, out, opts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *queryClient) LatestBeacon(ctx context.Context, in *QueryLatestBeaconRequest, opts ...grpc.CallOption) (*QueryLatestBeaconResponse, error) {
	out := new(QueryLatestBeaconResponse)
	err := c.cc.Invoke(ctx, "/vrf.v1.Query/LatestBeacon", in, out, opts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *queryClient) Params(ctx context.Context, in *QueryParamsRequest, opts ...grpc.CallOption) (*QueryParamsResponse, error) {
	out := new(QueryParamsResponse)
	err := c.cc.Invoke(ctx, "/vrf.v1.Query/Params", in, out, opts...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func init() {
	proto.RegisterFile("vrf/v1/query.proto", fileDescriptor_vrf_v1_query)
	proto.RegisterType((*QueryGetBeaconRequest)(nil), "vrf.v1.QueryGetBeaconRequest")
	proto.RegisterType((*QueryGetBeaconResponse)(nil), "vrf.v1.QueryGetBeaconResponse")
	proto.RegisterType((*QueryLatestBeaconRequest)(nil), "vrf.v1.QueryLatestBeaconRequest")
	proto.RegisterType((*QueryLatestBeaconResponse)(nil), "vrf.v1.QueryLatestBeaconResponse")
	proto.RegisterType((*QueryParamsRequest)(nil), "vrf.v1.QueryParamsRequest")
	proto.RegisterType((*QueryParamsResponse)(nil), "vrf.v1.QueryParamsResponse")
}

func (*QueryGetBeaconRequest) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{0}
}

func (*QueryGetBeaconResponse) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{1}
}

func (*QueryLatestBeaconRequest) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{2}
}

func (*QueryLatestBeaconResponse) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{3}
}

func (*QueryParamsRequest) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{4}
}

func (*QueryParamsResponse) Descriptor() ([]byte, []int) {
	return fileDescriptor_vrf_v1_query, []int{5}
}

// 315 bytes of a gzipped FileDescriptorProto for vrf/v1/query.proto
var fileDescriptor_vrf_v1_query = []byte{
	0x1f, 0x8b, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0x9c, 0x92, 0xcf, 0x4a, 0xf4, 0x30,
	0x14, 0xc5, 0x19, 0xf8, 0xbe, 0x80, 0x57, 0x11, 0x89, 0xe3, 0x30, 0xc6, 0x3f, 0xcc, 0x54, 0x10,
	0x17, 0xd2, 0x30, 0xe3, 0xda, 0x85, 0xb3, 0x50, 0x14, 0x17, 0x5a, 0x77, 0xee, 0xd2, 0x9a, 0x69,
	0x0b, 0x36, 0xb7, 0xd3, 0xa4, 0xc5, 0x79, 0x66, 0x5f, 0x42, 0x9a, 0xa6, 0x62, 0xa5, 0xba, 0x70,
	0x99, 0x7b, 0xce, 0xfd, 0x9d, 0xe4, 0x10, 0xa0, 0x55, 0xb1, 0xe4, 0xd5, 0x8c, 0xaf, 0x4a, 0x59,
	0xac, 0xfd, 0xbc, 0x40, 0x83, 0x94, 0x54, 0xc5, 0xd2, 0xaf, 0x66, 0x6c, 0xc7, 0x69, 0xf5, 0xd1,
	0x2a, 0xec, 0x30, 0x46, 0x8c, 0x5f, 0x25, 0x17, 0x79, 0xca, 0x85, 0x52, 0x68, 0x84, 0x49, 0x51,
	0xe9, 0x46, 0xf5, 0x38, 0xec, 0x3d, 0xd6, 0x98, 0x1b, 0x69, 0x16, 0x52, 0x44, 0xa8, 0x02, 0xb9,
	0x2a, 0xa5, 0x36, 0x74, 0x04, 0x24, 0x91, 0x69, 0x9c, 0x98, 0xf1, 0x60, 0x32, 0x38, 0xfb, 0x17,
	0xb8, 0x93, 0x77, 0x0d, 0xa3, 0xef, 0x0b, 0x3a, 0x47, 0xa5, 0x25, 0x3d, 0x07, 0x12, 0xda, 0x89,
	0xdd, 0xd8, 0x9c, 0x0f, 0xfd, 0xe6, 0x4e, 0x7e, 0x20, 0xd4, 0x0b, 0x66, 0xce, 0xed, 0x3c, 0x1e,
	0x83, 0xb1, 0xe5, 0xdc, 0x0b, 0x23, 0x75, 0x37, 0xdb, 0xbb, 0x85, 0xfd, 0x1e, 0xed, 0x4f, 0x31,
	0x43, 0xa0, 0x16, 0xf5, 0x20, 0x0a, 0x91, 0xe9, 0x36, 0xe0, 0x12, 0x76, 0x3b, 0x53, 0x87, 0x3e,
	0x05, 0x92, 0xdb, 0x89, 0x43, 0x6f, 0xb7, 0x68, 0xe7, 0x73, 0xea, 0xfc, 0x7d, 0x00, 0xff, 0xed,
	0x3e, 0xbd, 0x83, 0x8d, 0xcf, 0x22, 0xe8, 0x51, 0x6b, 0xef, 0x6d, 0x94, 0x1d, 0xff, 0x24, 0xbb,
	0xf4, 0x27, 0xd8, 0xfa, 0xfa, 0x60, 0x3a, 0xe9, 0xf8, 0x7b, 0x7a, 0x62, 0xd3, 0x5f, 0x1c, 0x0e,
	0x7a, 0x05, 0xa4, 0xb9, 0x3c, 0x65, 0x1d, 0x73, 0xa7, 0x0f, 0x76, 0xd0, 0xab, 0x35, 0x88, 0xc5,
	0xc9, 0xf3, 0x34, 0x4e, 0x4d, 0x52, 0x86, 0x7e, 0x84, 0x19, 0x8f, 0x50, 0x67, 0xa8, 0xb9, 0xac,
	0x32, 0xfe, 0x56, 0xff, 0x32, 0x6e, 0xd6, 0xb9, 0xd4, 0x21, 0xb1, 0xdf, 0xe9, 0xe2, 0x23, 0x00,
	0x00, 0xff, 0xff, 0x07, 0x9e, 0xf4, 0x72, 0x9c, 0x02, 0x00, 0x00,
}

func encodeVarintQuery(dAtA []byte, offset int, v uint64) int {
	offset -= sovQuery(v)
	base := offset
	for v >= 1<<7 {
		dAtA[offset] = uint8(v&0x7f | 0x80)
		v >>= 7
		offset++
	}
	dAtA[offset] = uint8(v)
	return base
}

func sovQuery(x uint64) (n int) {
	return (math_bits.Len64(x|1) + 6) / 7
}

func skipQuery(dAtA []byte) (n int, err error) {
	l := len(dAtA)
	iNdEx := 0
	depth := 0
	for iNdEx < l {
		var wire uint64
		for shift := uint(0); ; shift += 7 {
			if shift >= 64 {
				return 0, fmt.Errorf("proto: integer overflow")
			}
			if iNdEx >= l {
				return 0, io.ErrUnexpectedEOF
			}
			b := dAtA[iNdEx]
			iNdEx++
			wire |= uint64(b&0x7F) << shift
			if b < 0x80 {
				break
			}
		}
		wireType := int(wire & 0x7)
		switch wireType {
		case 0:
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return 0, fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return 0, io.ErrUnexpectedEOF
				}
				iNdEx++
				if dAtA[iNdEx-1] < 0x80 {
					break
				}
			}
		case 1:
			iNdEx += 8
		case 2:
			var length int
			for shift := uint(0); ; shift += 7 {
				if shift >= 64 {
					return 0, fmt.Errorf("proto: integer overflow")
				}
				if iNdEx >= l {
					return 0, io.ErrUnexpectedEOF
				}
				b := dAtA[iNdEx]
				iNdEx++
				length |= (int(b) & 0x7F) << shift
				if b < 0x80 {
					break
				}
			}
			if length < 0 {
				return 0, fmt.Errorf("proto: negative length found during unmarshaling")
			}
			iNdEx += length
		case 3:
			depth++
		case 4:
			if depth == 0 {
				return 0, fmt.Errorf("proto: unexpected end group")
			}
			depth--
		case 5:
			iNdEx += 4
		default:
			return 0, fmt.Errorf("proto: illegal wireType %d", wireType)
		}
		if iNdEx < 0 {
			return 0, fmt.Errorf("proto: negative position after skip")
		}
		if depth == 0 {
			return iNdEx, nil
		}
	}
	return 0, io.ErrUnexpectedEOF
}
