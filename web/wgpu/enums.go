// Code generated from the enum values of github.com/cogentcore/webgpu (webgpu.h
// numbering), so that programs written for it build with this package. DO NOT EDIT.

package wgpu

type TextureFormat uint32

const (
	TextureFormatUndefined            TextureFormat = 0x00000000
	TextureFormatR8Unorm              TextureFormat = 0x00000001
	TextureFormatR8Snorm              TextureFormat = 0x00000002
	TextureFormatR8Uint               TextureFormat = 0x00000003
	TextureFormatR8Sint               TextureFormat = 0x00000004
	TextureFormatR16Uint              TextureFormat = 0x00000005
	TextureFormatR16Sint              TextureFormat = 0x00000006
	TextureFormatR16Float             TextureFormat = 0x00000007
	TextureFormatRG8Unorm             TextureFormat = 0x00000008
	TextureFormatRG8Snorm             TextureFormat = 0x00000009
	TextureFormatRG8Uint              TextureFormat = 0x0000000a
	TextureFormatRG8Sint              TextureFormat = 0x0000000b
	TextureFormatR32Float             TextureFormat = 0x0000000c
	TextureFormatR32Uint              TextureFormat = 0x0000000d
	TextureFormatR32Sint              TextureFormat = 0x0000000e
	TextureFormatRG16Uint             TextureFormat = 0x0000000f
	TextureFormatRG16Sint             TextureFormat = 0x00000010
	TextureFormatRG16Float            TextureFormat = 0x00000011
	TextureFormatRGBA8Unorm           TextureFormat = 0x00000012
	TextureFormatRGBA8UnormSrgb       TextureFormat = 0x00000013
	TextureFormatRGBA8Snorm           TextureFormat = 0x00000014
	TextureFormatRGBA8Uint            TextureFormat = 0x00000015
	TextureFormatRGBA8Sint            TextureFormat = 0x00000016
	TextureFormatBGRA8Unorm           TextureFormat = 0x00000017
	TextureFormatBGRA8UnormSrgb       TextureFormat = 0x00000018
	TextureFormatRGB10A2Uint          TextureFormat = 0x00000019
	TextureFormatRGB10A2Unorm         TextureFormat = 0x0000001a
	TextureFormatRG11B10Ufloat        TextureFormat = 0x0000001b
	TextureFormatRGB9E5Ufloat         TextureFormat = 0x0000001c
	TextureFormatRG32Float            TextureFormat = 0x0000001d
	TextureFormatRG32Uint             TextureFormat = 0x0000001e
	TextureFormatRG32Sint             TextureFormat = 0x0000001f
	TextureFormatRGBA16Uint           TextureFormat = 0x00000020
	TextureFormatRGBA16Sint           TextureFormat = 0x00000021
	TextureFormatRGBA16Float          TextureFormat = 0x00000022
	TextureFormatRGBA32Float          TextureFormat = 0x00000023
	TextureFormatRGBA32Uint           TextureFormat = 0x00000024
	TextureFormatRGBA32Sint           TextureFormat = 0x00000025
	TextureFormatStencil8             TextureFormat = 0x00000026
	TextureFormatDepth16Unorm         TextureFormat = 0x00000027
	TextureFormatDepth24Plus          TextureFormat = 0x00000028
	TextureFormatDepth24PlusStencil8  TextureFormat = 0x00000029
	TextureFormatDepth32Float         TextureFormat = 0x0000002a
	TextureFormatDepth32FloatStencil8 TextureFormat = 0x0000002b
	TextureFormatBC1RGBAUnorm         TextureFormat = 0x0000002c
	TextureFormatBC1RGBAUnormSrgb     TextureFormat = 0x0000002d
	TextureFormatBC2RGBAUnorm         TextureFormat = 0x0000002e
	TextureFormatBC2RGBAUnormSrgb     TextureFormat = 0x0000002f
	TextureFormatBC3RGBAUnorm         TextureFormat = 0x00000030
	TextureFormatBC3RGBAUnormSrgb     TextureFormat = 0x00000031
	TextureFormatBC4RUnorm            TextureFormat = 0x00000032
	TextureFormatBC4RSnorm            TextureFormat = 0x00000033
	TextureFormatBC5RGUnorm           TextureFormat = 0x00000034
	TextureFormatBC5RGSnorm           TextureFormat = 0x00000035
	TextureFormatBC6HRGBUfloat        TextureFormat = 0x00000036
	TextureFormatBC6HRGBFloat         TextureFormat = 0x00000037
	TextureFormatBC7RGBAUnorm         TextureFormat = 0x00000038
	TextureFormatBC7RGBAUnormSrgb     TextureFormat = 0x00000039
	TextureFormatETC2RGB8Unorm        TextureFormat = 0x0000003a
	TextureFormatETC2RGB8UnormSrgb    TextureFormat = 0x0000003b
	TextureFormatETC2RGB8A1Unorm      TextureFormat = 0x0000003c
	TextureFormatETC2RGB8A1UnormSrgb  TextureFormat = 0x0000003d
	TextureFormatETC2RGBA8Unorm       TextureFormat = 0x0000003e
	TextureFormatETC2RGBA8UnormSrgb   TextureFormat = 0x0000003f
	TextureFormatEACR11Unorm          TextureFormat = 0x00000040
	TextureFormatEACR11Snorm          TextureFormat = 0x00000041
	TextureFormatEACRG11Unorm         TextureFormat = 0x00000042
	TextureFormatEACRG11Snorm         TextureFormat = 0x00000043
	TextureFormatASTC4x4Unorm         TextureFormat = 0x00000044
	TextureFormatASTC4x4UnormSrgb     TextureFormat = 0x00000045
	TextureFormatASTC5x4Unorm         TextureFormat = 0x00000046
	TextureFormatASTC5x4UnormSrgb     TextureFormat = 0x00000047
	TextureFormatASTC5x5Unorm         TextureFormat = 0x00000048
	TextureFormatASTC5x5UnormSrgb     TextureFormat = 0x00000049
	TextureFormatASTC6x5Unorm         TextureFormat = 0x0000004a
	TextureFormatASTC6x5UnormSrgb     TextureFormat = 0x0000004b
	TextureFormatASTC6x6Unorm         TextureFormat = 0x0000004c
	TextureFormatASTC6x6UnormSrgb     TextureFormat = 0x0000004d
	TextureFormatASTC8x5Unorm         TextureFormat = 0x0000004e
	TextureFormatASTC8x5UnormSrgb     TextureFormat = 0x0000004f
	TextureFormatASTC8x6Unorm         TextureFormat = 0x00000050
	TextureFormatASTC8x6UnormSrgb     TextureFormat = 0x00000051
	TextureFormatASTC8x8Unorm         TextureFormat = 0x00000052
	TextureFormatASTC8x8UnormSrgb     TextureFormat = 0x00000053
	TextureFormatASTC10x5Unorm        TextureFormat = 0x00000054
	TextureFormatASTC10x5UnormSrgb    TextureFormat = 0x00000055
	TextureFormatASTC10x6Unorm        TextureFormat = 0x00000056
	TextureFormatASTC10x6UnormSrgb    TextureFormat = 0x00000057
	TextureFormatASTC10x8Unorm        TextureFormat = 0x00000058
	TextureFormatASTC10x8UnormSrgb    TextureFormat = 0x00000059
	TextureFormatASTC10x10Unorm       TextureFormat = 0x0000005a
	TextureFormatASTC10x10UnormSrgb   TextureFormat = 0x0000005b
	TextureFormatASTC12x10Unorm       TextureFormat = 0x0000005c
	TextureFormatASTC12x10UnormSrgb   TextureFormat = 0x0000005d
	TextureFormatASTC12x12Unorm       TextureFormat = 0x0000005e
	TextureFormatASTC12x12UnormSrgb   TextureFormat = 0x0000005f
)

func (v TextureFormat) String() string {
	switch v {
	case TextureFormatUndefined:
		return "undefined"
	case TextureFormatR8Unorm:
		return "r8unorm"
	case TextureFormatR8Snorm:
		return "r8snorm"
	case TextureFormatR8Uint:
		return "r8uint"
	case TextureFormatR8Sint:
		return "r8sint"
	case TextureFormatR16Uint:
		return "r16uint"
	case TextureFormatR16Sint:
		return "r16sint"
	case TextureFormatR16Float:
		return "r16float"
	case TextureFormatRG8Unorm:
		return "rg8unorm"
	case TextureFormatRG8Snorm:
		return "rg8snorm"
	case TextureFormatRG8Uint:
		return "rg8uint"
	case TextureFormatRG8Sint:
		return "rg8sint"
	case TextureFormatR32Float:
		return "r32float"
	case TextureFormatR32Uint:
		return "r32uint"
	case TextureFormatR32Sint:
		return "r32sint"
	case TextureFormatRG16Uint:
		return "rg16uint"
	case TextureFormatRG16Sint:
		return "rg16sint"
	case TextureFormatRG16Float:
		return "rg16float"
	case TextureFormatRGBA8Unorm:
		return "rgba8unorm"
	case TextureFormatRGBA8UnormSrgb:
		return "rgba8unorm-srgb"
	case TextureFormatRGBA8Snorm:
		return "rgba8snorm"
	case TextureFormatRGBA8Uint:
		return "rgba8uint"
	case TextureFormatRGBA8Sint:
		return "rgba8sint"
	case TextureFormatBGRA8Unorm:
		return "bgra8unorm"
	case TextureFormatBGRA8UnormSrgb:
		return "bgra8unorm-srgb"
	case TextureFormatRGB10A2Uint:
		return "rgb10a2uint"
	case TextureFormatRGB10A2Unorm:
		return "rgb10a2unorm"
	case TextureFormatRG11B10Ufloat:
		return "rg11b10ufloat"
	case TextureFormatRGB9E5Ufloat:
		return "rgb9e5ufloat"
	case TextureFormatRG32Float:
		return "rg32float"
	case TextureFormatRG32Uint:
		return "rg32uint"
	case TextureFormatRG32Sint:
		return "rg32sint"
	case TextureFormatRGBA16Uint:
		return "rgba16uint"
	case TextureFormatRGBA16Sint:
		return "rgba16sint"
	case TextureFormatRGBA16Float:
		return "rgba16float"
	case TextureFormatRGBA32Float:
		return "rgba32float"
	case TextureFormatRGBA32Uint:
		return "rgba32uint"
	case TextureFormatRGBA32Sint:
		return "rgba32sint"
	case TextureFormatStencil8:
		return "stencil8"
	case TextureFormatDepth16Unorm:
		return "depth16unorm"
	case TextureFormatDepth24Plus:
		return "depth24plus"
	case TextureFormatDepth24PlusStencil8:
		return "depth24plus-stencil8"
	case TextureFormatDepth32Float:
		return "depth32float"
	case TextureFormatDepth32FloatStencil8:
		return "depth32float-stencil8"
	case TextureFormatBC1RGBAUnorm:
		return "bc1rgba-unorm"
	case TextureFormatBC1RGBAUnormSrgb:
		return "bc1rgba-unorm-srgb"
	case TextureFormatBC2RGBAUnorm:
		return "bc2rgba-unorm"
	case TextureFormatBC2RGBAUnormSrgb:
		return "bc2rgba-unorm-srgb"
	case TextureFormatBC3RGBAUnorm:
		return "bc3rgba-unorm"
	case TextureFormatBC3RGBAUnormSrgb:
		return "bc3rgba-unorm-srgb"
	case TextureFormatBC4RUnorm:
		return "bc4r-unorm"
	case TextureFormatBC4RSnorm:
		return "bc4r-snorm"
	case TextureFormatBC5RGUnorm:
		return "bc5rg-unorm"
	case TextureFormatBC5RGSnorm:
		return "bc5rg-snorm"
	case TextureFormatBC6HRGBUfloat:
		return "bc6hrgb-ufloat"
	case TextureFormatBC6HRGBFloat:
		return "bc6hrgb-float"
	case TextureFormatBC7RGBAUnorm:
		return "bc7rgba-unorm"
	case TextureFormatBC7RGBAUnormSrgb:
		return "bc7rgba-unorm-srgb"
	case TextureFormatETC2RGB8Unorm:
		return "etc2rgb8unorm"
	case TextureFormatETC2RGB8UnormSrgb:
		return "etc2rgb8unorm-srgb"
	case TextureFormatETC2RGB8A1Unorm:
		return "etc2rgb8a1unorm"
	case TextureFormatETC2RGB8A1UnormSrgb:
		return "etc2rgb8a1unorm-srgb"
	case TextureFormatETC2RGBA8Unorm:
		return "etc2rgba8unorm"
	case TextureFormatETC2RGBA8UnormSrgb:
		return "etc2rgba8unorm-srgb"
	case TextureFormatEACR11Unorm:
		return "eacr11unorm"
	case TextureFormatEACR11Snorm:
		return "eacr11snorm"
	case TextureFormatEACRG11Unorm:
		return "eacrg11unorm"
	case TextureFormatEACRG11Snorm:
		return "eacrg11snorm"
	case TextureFormatASTC4x4Unorm:
		return "astc4x4unorm"
	case TextureFormatASTC4x4UnormSrgb:
		return "astc4x4unorm-srgb"
	case TextureFormatASTC5x4Unorm:
		return "astc5x4unorm"
	case TextureFormatASTC5x4UnormSrgb:
		return "astc5x4unorm-srgb"
	case TextureFormatASTC5x5Unorm:
		return "astc5x5unorm"
	case TextureFormatASTC5x5UnormSrgb:
		return "astc5x5unorm-srgb"
	case TextureFormatASTC6x5Unorm:
		return "astc6x5unorm"
	case TextureFormatASTC6x5UnormSrgb:
		return "astc6x5unorm-srgb"
	case TextureFormatASTC6x6Unorm:
		return "astc6x6unorm"
	case TextureFormatASTC6x6UnormSrgb:
		return "astc6x6unorm-srgb"
	case TextureFormatASTC8x5Unorm:
		return "astc8x5unorm"
	case TextureFormatASTC8x5UnormSrgb:
		return "astc8x5unorm-srgb"
	case TextureFormatASTC8x6Unorm:
		return "astc8x6unorm"
	case TextureFormatASTC8x6UnormSrgb:
		return "astc8x6unorm-srgb"
	case TextureFormatASTC8x8Unorm:
		return "astc8x8unorm"
	case TextureFormatASTC8x8UnormSrgb:
		return "astc8x8unorm-srgb"
	case TextureFormatASTC10x5Unorm:
		return "astc10x5unorm"
	case TextureFormatASTC10x5UnormSrgb:
		return "astc10x5unorm-srgb"
	case TextureFormatASTC10x6Unorm:
		return "astc10x6unorm"
	case TextureFormatASTC10x6UnormSrgb:
		return "astc10x6unorm-srgb"
	case TextureFormatASTC10x8Unorm:
		return "astc10x8unorm"
	case TextureFormatASTC10x8UnormSrgb:
		return "astc10x8unorm-srgb"
	case TextureFormatASTC10x10Unorm:
		return "astc10x10unorm"
	case TextureFormatASTC10x10UnormSrgb:
		return "astc10x10unorm-srgb"
	case TextureFormatASTC12x10Unorm:
		return "astc12x10unorm"
	case TextureFormatASTC12x10UnormSrgb:
		return "astc12x10unorm-srgb"
	case TextureFormatASTC12x12Unorm:
		return "astc12x12unorm"
	case TextureFormatASTC12x12UnormSrgb:
		return "astc12x12unorm-srgb"
	default:
		return ""
	}
}

type VertexFormat uint32

const (
	VertexFormatUndefined VertexFormat = 0x00000000
	VertexFormatUint8x2   VertexFormat = 0x00000001
	VertexFormatUint8x4   VertexFormat = 0x00000002
	VertexFormatSint8x2   VertexFormat = 0x00000003
	VertexFormatSint8x4   VertexFormat = 0x00000004
	VertexFormatUnorm8x2  VertexFormat = 0x00000005
	VertexFormatUnorm8x4  VertexFormat = 0x00000006
	VertexFormatSnorm8x2  VertexFormat = 0x00000007
	VertexFormatSnorm8x4  VertexFormat = 0x00000008
	VertexFormatUint16x2  VertexFormat = 0x00000009
	VertexFormatUint16x4  VertexFormat = 0x0000000a
	VertexFormatSint16x2  VertexFormat = 0x0000000b
	VertexFormatSint16x4  VertexFormat = 0x0000000c
	VertexFormatUnorm16x2 VertexFormat = 0x0000000d
	VertexFormatUnorm16x4 VertexFormat = 0x0000000e
	VertexFormatSnorm16x2 VertexFormat = 0x0000000f
	VertexFormatSnorm16x4 VertexFormat = 0x00000010
	VertexFormatFloat16x2 VertexFormat = 0x00000011
	VertexFormatFloat16x4 VertexFormat = 0x00000012
	VertexFormatFloat32   VertexFormat = 0x00000013
	VertexFormatFloat32x2 VertexFormat = 0x00000014
	VertexFormatFloat32x3 VertexFormat = 0x00000015
	VertexFormatFloat32x4 VertexFormat = 0x00000016
	VertexFormatUint32    VertexFormat = 0x00000017
	VertexFormatUint32x2  VertexFormat = 0x00000018
	VertexFormatUint32x3  VertexFormat = 0x00000019
	VertexFormatUint32x4  VertexFormat = 0x0000001a
	VertexFormatSint32    VertexFormat = 0x0000001b
	VertexFormatSint32x2  VertexFormat = 0x0000001c
	VertexFormatSint32x3  VertexFormat = 0x0000001d
	VertexFormatSint32x4  VertexFormat = 0x0000001e
)

func (v VertexFormat) String() string {
	switch v {
	case VertexFormatUndefined:
		return "undefined"
	case VertexFormatUint8x2:
		return "uint8x2"
	case VertexFormatUint8x4:
		return "uint8x4"
	case VertexFormatSint8x2:
		return "sint8x2"
	case VertexFormatSint8x4:
		return "sint8x4"
	case VertexFormatUnorm8x2:
		return "unorm8x2"
	case VertexFormatUnorm8x4:
		return "unorm8x4"
	case VertexFormatSnorm8x2:
		return "snorm8x2"
	case VertexFormatSnorm8x4:
		return "snorm8x4"
	case VertexFormatUint16x2:
		return "uint16x2"
	case VertexFormatUint16x4:
		return "uint16x4"
	case VertexFormatSint16x2:
		return "sint16x2"
	case VertexFormatSint16x4:
		return "sint16x4"
	case VertexFormatUnorm16x2:
		return "unorm16x2"
	case VertexFormatUnorm16x4:
		return "unorm16x4"
	case VertexFormatSnorm16x2:
		return "snorm16x2"
	case VertexFormatSnorm16x4:
		return "snorm16x4"
	case VertexFormatFloat16x2:
		return "float16x2"
	case VertexFormatFloat16x4:
		return "float16x4"
	case VertexFormatFloat32:
		return "float32"
	case VertexFormatFloat32x2:
		return "float32x2"
	case VertexFormatFloat32x3:
		return "float32x3"
	case VertexFormatFloat32x4:
		return "float32x4"
	case VertexFormatUint32:
		return "uint32"
	case VertexFormatUint32x2:
		return "uint32x2"
	case VertexFormatUint32x3:
		return "uint32x3"
	case VertexFormatUint32x4:
		return "uint32x4"
	case VertexFormatSint32:
		return "sint32"
	case VertexFormatSint32x2:
		return "sint32x2"
	case VertexFormatSint32x3:
		return "sint32x3"
	case VertexFormatSint32x4:
		return "sint32x4"
	default:
		return ""
	}
}

type BufferBindingType uint32

const (
	BufferBindingTypeUndefined       BufferBindingType = 0x00000000
	BufferBindingTypeUniform         BufferBindingType = 0x00000001
	BufferBindingTypeStorage         BufferBindingType = 0x00000002
	BufferBindingTypeReadOnlyStorage BufferBindingType = 0x00000003
)

func (v BufferBindingType) String() string {
	switch v {
	case BufferBindingTypeUndefined:
		return "undefined"
	case BufferBindingTypeUniform:
		return "uniform"
	case BufferBindingTypeStorage:
		return "storage"
	case BufferBindingTypeReadOnlyStorage:
		return "read-only-storage"
	default:
		return ""
	}
}

type PrimitiveTopology uint32

const (
	PrimitiveTopologyPointList     PrimitiveTopology = 0x00000000
	PrimitiveTopologyLineList      PrimitiveTopology = 0x00000001
	PrimitiveTopologyLineStrip     PrimitiveTopology = 0x00000002
	PrimitiveTopologyTriangleList  PrimitiveTopology = 0x00000003
	PrimitiveTopologyTriangleStrip PrimitiveTopology = 0x00000004
)

func (v PrimitiveTopology) String() string {
	switch v {
	case PrimitiveTopologyPointList:
		return "point-list"
	case PrimitiveTopologyLineList:
		return "line-list"
	case PrimitiveTopologyLineStrip:
		return "line-strip"
	case PrimitiveTopologyTriangleList:
		return "triangle-list"
	case PrimitiveTopologyTriangleStrip:
		return "triangle-strip"
	default:
		return ""
	}
}

type FrontFace uint32

const (
	FrontFaceCCW FrontFace = 0x00000000
	FrontFaceCW  FrontFace = 0x00000001
)

func (v FrontFace) String() string {
	switch v {
	case FrontFaceCCW:
		return "ccw"
	case FrontFaceCW:
		return "cw"
	default:
		return ""
	}
}

type CullMode uint32

const (
	CullModeNone  CullMode = 0x00000000
	CullModeFront CullMode = 0x00000001
	CullModeBack  CullMode = 0x00000002
)

func (v CullMode) String() string {
	switch v {
	case CullModeNone:
		return "none"
	case CullModeFront:
		return "front"
	case CullModeBack:
		return "back"
	default:
		return ""
	}
}

type IndexFormat uint32

const (
	IndexFormatUndefined IndexFormat = 0x00000000
	IndexFormatUint16    IndexFormat = 0x00000001
	IndexFormatUint32    IndexFormat = 0x00000002
)

func (v IndexFormat) String() string {
	switch v {
	case IndexFormatUndefined:
		return "undefined"
	case IndexFormatUint16:
		return "uint16"
	case IndexFormatUint32:
		return "uint32"
	default:
		return ""
	}
}

type VertexStepMode uint32

const (
	VertexStepModeVertex              VertexStepMode = 0x00000000
	VertexStepModeInstance            VertexStepMode = 0x00000001
	VertexStepModeVertexBufferNotUsed VertexStepMode = 0x00000002
)

func (v VertexStepMode) String() string {
	switch v {
	case VertexStepModeVertex:
		return "vertex"
	case VertexStepModeInstance:
		return "instance"
	case VertexStepModeVertexBufferNotUsed:
		return "vertex-buffer-not-used"
	default:
		return ""
	}
}

type LoadOp uint32

const (
	LoadOpUndefined LoadOp = 0x00000000
	LoadOpClear     LoadOp = 0x00000001
	LoadOpLoad      LoadOp = 0x00000002
)

func (v LoadOp) String() string {
	switch v {
	case LoadOpUndefined:
		return "undefined"
	case LoadOpClear:
		return "clear"
	case LoadOpLoad:
		return "load"
	default:
		return ""
	}
}

type StoreOp uint32

const (
	StoreOpUndefined StoreOp = 0x00000000
	StoreOpStore     StoreOp = 0x00000001
	StoreOpDiscard   StoreOp = 0x00000002
)

func (v StoreOp) String() string {
	switch v {
	case StoreOpUndefined:
		return "undefined"
	case StoreOpStore:
		return "store"
	case StoreOpDiscard:
		return "discard"
	default:
		return ""
	}
}

type PowerPreference uint32

const (
	PowerPreferenceUndefined       PowerPreference = 0x00000000
	PowerPreferenceLowPower        PowerPreference = 0x00000001
	PowerPreferenceHighPerformance PowerPreference = 0x00000002
)

func (v PowerPreference) String() string {
	switch v {
	case PowerPreferenceUndefined:
		return "undefined"
	case PowerPreferenceLowPower:
		return "low-power"
	case PowerPreferenceHighPerformance:
		return "high-performance"
	default:
		return ""
	}
}

type CompositeAlphaMode uint32

const (
	CompositeAlphaModeAuto            CompositeAlphaMode = 0x00000000
	CompositeAlphaModeOpaque          CompositeAlphaMode = 0x00000001
	CompositeAlphaModePremultiplied   CompositeAlphaMode = 0x00000002
	CompositeAlphaModeUnpremultiplied CompositeAlphaMode = 0x00000003
	CompositeAlphaModeInherit         CompositeAlphaMode = 0x00000004
)

func (v CompositeAlphaMode) String() string {
	switch v {
	case CompositeAlphaModeAuto:
		return "auto"
	case CompositeAlphaModeOpaque:
		return "opaque"
	case CompositeAlphaModePremultiplied:
		return "premultiplied"
	case CompositeAlphaModeUnpremultiplied:
		return "unpremultiplied"
	case CompositeAlphaModeInherit:
		return "inherit"
	default:
		return ""
	}
}

type PresentMode uint32

const (
	PresentModeFifo        PresentMode = 0x00000000
	PresentModeFifoRelaxed PresentMode = 0x00000001
	PresentModeImmediate   PresentMode = 0x00000002
	PresentModeMailbox     PresentMode = 0x00000003
)

func (v PresentMode) String() string {
	switch v {
	case PresentModeFifo:
		return "fifo"
	case PresentModeFifoRelaxed:
		return "fifo-relaxed"
	case PresentModeImmediate:
		return "immediate"
	case PresentModeMailbox:
		return "mailbox"
	default:
		return ""
	}
}

type BufferUsage uint32

const (
	BufferUsageNone         BufferUsage = 0x00000000
	BufferUsageMapRead      BufferUsage = 0x00000001
	BufferUsageMapWrite     BufferUsage = 0x00000002
	BufferUsageCopySrc      BufferUsage = 0x00000004
	BufferUsageCopyDst      BufferUsage = 0x00000008
	BufferUsageIndex        BufferUsage = 0x00000010
	BufferUsageVertex       BufferUsage = 0x00000020
	BufferUsageUniform      BufferUsage = 0x00000040
	BufferUsageStorage      BufferUsage = 0x00000080
	BufferUsageIndirect     BufferUsage = 0x00000100
	BufferUsageQueryResolve BufferUsage = 0x00000200
)

func (v BufferUsage) String() string {
	switch v {
	case BufferUsageNone:
		return "none"
	case BufferUsageMapRead:
		return "map-read"
	case BufferUsageMapWrite:
		return "map-write"
	case BufferUsageCopySrc:
		return "copy-src"
	case BufferUsageCopyDst:
		return "copy-dst"
	case BufferUsageIndex:
		return "index"
	case BufferUsageVertex:
		return "vertex"
	case BufferUsageUniform:
		return "uniform"
	case BufferUsageStorage:
		return "storage"
	case BufferUsageIndirect:
		return "indirect"
	case BufferUsageQueryResolve:
		return "query-resolve"
	default:
		return ""
	}
}

type TextureUsage uint32

const (
	TextureUsageNone             TextureUsage = 0x00000000
	TextureUsageCopySrc          TextureUsage = 0x00000001
	TextureUsageCopyDst          TextureUsage = 0x00000002
	TextureUsageTextureBinding   TextureUsage = 0x00000004
	TextureUsageStorageBinding   TextureUsage = 0x00000008
	TextureUsageRenderAttachment TextureUsage = 0x00000010
)

func (v TextureUsage) String() string {
	switch v {
	case TextureUsageNone:
		return "none"
	case TextureUsageCopySrc:
		return "copy-src"
	case TextureUsageCopyDst:
		return "copy-dst"
	case TextureUsageTextureBinding:
		return "texture-binding"
	case TextureUsageStorageBinding:
		return "storage-binding"
	case TextureUsageRenderAttachment:
		return "render-attachment"
	default:
		return ""
	}
}

type ShaderStage uint32

const (
	ShaderStageNone     ShaderStage = 0x00000000
	ShaderStageVertex   ShaderStage = 0x00000001
	ShaderStageFragment ShaderStage = 0x00000002
	ShaderStageCompute  ShaderStage = 0x00000004
)

func (v ShaderStage) String() string {
	switch v {
	case ShaderStageNone:
		return "none"
	case ShaderStageVertex:
		return "vertex"
	case ShaderStageFragment:
		return "fragment"
	case ShaderStageCompute:
		return "compute"
	default:
		return ""
	}
}

type MapMode uint32

const (
	MapModeNone  MapMode = 0x00000000
	MapModeRead  MapMode = 0x00000001
	MapModeWrite MapMode = 0x00000002
)

func (v MapMode) String() string {
	switch v {
	case MapModeNone:
		return "none"
	case MapModeRead:
		return "read"
	case MapModeWrite:
		return "write"
	default:
		return ""
	}
}

type ColorWriteMask uint32

const (
	ColorWriteMaskNone  ColorWriteMask = 0x00000000
	ColorWriteMaskRed   ColorWriteMask = 0x00000001
	ColorWriteMaskGreen ColorWriteMask = 0x00000002
	ColorWriteMaskBlue  ColorWriteMask = 0x00000004
	ColorWriteMaskAlpha ColorWriteMask = 0x00000008
	ColorWriteMaskAll   ColorWriteMask = 0x0000000f
)

func (v ColorWriteMask) String() string {
	switch v {
	case ColorWriteMaskNone:
		return "none"
	case ColorWriteMaskRed:
		return "red"
	case ColorWriteMaskGreen:
		return "green"
	case ColorWriteMaskBlue:
		return "blue"
	case ColorWriteMaskAlpha:
		return "alpha"
	case ColorWriteMaskAll:
		return "all"
	default:
		return ""
	}
}

type BufferMapAsyncStatus uint32

const (
	BufferMapAsyncStatusSuccess                 BufferMapAsyncStatus = 0x00000000
	BufferMapAsyncStatusValidationError         BufferMapAsyncStatus = 0x00000001
	BufferMapAsyncStatusUnknown                 BufferMapAsyncStatus = 0x00000002
	BufferMapAsyncStatusDeviceLost              BufferMapAsyncStatus = 0x00000003
	BufferMapAsyncStatusDestroyedBeforeCallback BufferMapAsyncStatus = 0x00000004
	BufferMapAsyncStatusUnmappedBeforeCallback  BufferMapAsyncStatus = 0x00000005
	BufferMapAsyncStatusMappingAlreadyPending   BufferMapAsyncStatus = 0x00000006
	BufferMapAsyncStatusOffsetOutOfRange        BufferMapAsyncStatus = 0x00000007
	BufferMapAsyncStatusSizeOutOfRange          BufferMapAsyncStatus = 0x00000008
)

func (v BufferMapAsyncStatus) String() string {
	switch v {
	case BufferMapAsyncStatusSuccess:
		return "success"
	case BufferMapAsyncStatusValidationError:
		return "validation-error"
	case BufferMapAsyncStatusUnknown:
		return "unknown"
	case BufferMapAsyncStatusDeviceLost:
		return "device-lost"
	case BufferMapAsyncStatusDestroyedBeforeCallback:
		return "destroyed-before-callback"
	case BufferMapAsyncStatusUnmappedBeforeCallback:
		return "unmapped-before-callback"
	case BufferMapAsyncStatusMappingAlreadyPending:
		return "mapping-already-pending"
	case BufferMapAsyncStatusOffsetOutOfRange:
		return "offset-out-of-range"
	case BufferMapAsyncStatusSizeOutOfRange:
		return "size-out-of-range"
	default:
		return ""
	}
}

type QueueWorkDoneStatus uint32

const (
	QueueWorkDoneStatusSuccess    QueueWorkDoneStatus = 0x00000000
	QueueWorkDoneStatusError      QueueWorkDoneStatus = 0x00000001
	QueueWorkDoneStatusUnknown    QueueWorkDoneStatus = 0x00000002
	QueueWorkDoneStatusDeviceLost QueueWorkDoneStatus = 0x00000003
)

func (v QueueWorkDoneStatus) String() string {
	switch v {
	case QueueWorkDoneStatusSuccess:
		return "success"
	case QueueWorkDoneStatusError:
		return "error"
	case QueueWorkDoneStatusUnknown:
		return "unknown"
	case QueueWorkDoneStatusDeviceLost:
		return "device-lost"
	default:
		return ""
	}
}

type BlendOperation uint32

const (
	BlendOperationAdd             BlendOperation = 0x00000000
	BlendOperationSubtract        BlendOperation = 0x00000001
	BlendOperationReverseSubtract BlendOperation = 0x00000002
	BlendOperationMin             BlendOperation = 0x00000003
	BlendOperationMax             BlendOperation = 0x00000004
)

func (v BlendOperation) String() string {
	switch v {
	case BlendOperationAdd:
		return "add"
	case BlendOperationSubtract:
		return "subtract"
	case BlendOperationReverseSubtract:
		return "reverse-subtract"
	case BlendOperationMin:
		return "min"
	case BlendOperationMax:
		return "max"
	default:
		return ""
	}
}

type BlendFactor uint32

const (
	BlendFactorZero              BlendFactor = 0x00000000
	BlendFactorOne               BlendFactor = 0x00000001
	BlendFactorSrc               BlendFactor = 0x00000002
	BlendFactorOneMinusSrc       BlendFactor = 0x00000003
	BlendFactorSrcAlpha          BlendFactor = 0x00000004
	BlendFactorOneMinusSrcAlpha  BlendFactor = 0x00000005
	BlendFactorDst               BlendFactor = 0x00000006
	BlendFactorOneMinusDst       BlendFactor = 0x00000007
	BlendFactorDstAlpha          BlendFactor = 0x00000008
	BlendFactorOneMinusDstAlpha  BlendFactor = 0x00000009
	BlendFactorSrcAlphaSaturated BlendFactor = 0x0000000a
	BlendFactorConstant          BlendFactor = 0x0000000b
	BlendFactorOneMinusConstant  BlendFactor = 0x0000000c
)

func (v BlendFactor) String() string {
	switch v {
	case BlendFactorZero:
		return "zero"
	case BlendFactorOne:
		return "one"
	case BlendFactorSrc:
		return "src"
	case BlendFactorOneMinusSrc:
		return "one-minus-src"
	case BlendFactorSrcAlpha:
		return "src-alpha"
	case BlendFactorOneMinusSrcAlpha:
		return "one-minus-src-alpha"
	case BlendFactorDst:
		return "dst"
	case BlendFactorOneMinusDst:
		return "one-minus-dst"
	case BlendFactorDstAlpha:
		return "dst-alpha"
	case BlendFactorOneMinusDstAlpha:
		return "one-minus-dst-alpha"
	case BlendFactorSrcAlphaSaturated:
		return "src-alpha-saturated"
	case BlendFactorConstant:
		return "constant"
	case BlendFactorOneMinusConstant:
		return "one-minus-constant"
	default:
		return ""
	}
}

type LogLevel uint32

const (
	LogLevelOff   LogLevel = 0x00000000
	LogLevelError LogLevel = 0x00000001
	LogLevelWarn  LogLevel = 0x00000002
	LogLevelInfo  LogLevel = 0x00000003
	LogLevelDebug LogLevel = 0x00000004
	LogLevelTrace LogLevel = 0x00000005
)

func (v LogLevel) String() string {
	switch v {
	case LogLevelOff:
		return "off"
	case LogLevelError:
		return "error"
	case LogLevelWarn:
		return "warn"
	case LogLevelInfo:
		return "info"
	case LogLevelDebug:
		return "debug"
	case LogLevelTrace:
		return "trace"
	default:
		return ""
	}
}

type SamplerBindingType uint32

const (
	SamplerBindingTypeUndefined    SamplerBindingType = 0x00000000
	SamplerBindingTypeFiltering    SamplerBindingType = 0x00000001
	SamplerBindingTypeNonFiltering SamplerBindingType = 0x00000002
	SamplerBindingTypeComparison   SamplerBindingType = 0x00000003
)

func (v SamplerBindingType) String() string {
	switch v {
	case SamplerBindingTypeUndefined:
		return "undefined"
	case SamplerBindingTypeFiltering:
		return "filtering"
	case SamplerBindingTypeNonFiltering:
		return "non-filtering"
	case SamplerBindingTypeComparison:
		return "comparison"
	default:
		return ""
	}
}

type TextureSampleType uint32

const (
	TextureSampleTypeUndefined         TextureSampleType = 0x00000000
	TextureSampleTypeFloat             TextureSampleType = 0x00000001
	TextureSampleTypeUnfilterableFloat TextureSampleType = 0x00000002
	TextureSampleTypeDepth             TextureSampleType = 0x00000003
	TextureSampleTypeSint              TextureSampleType = 0x00000004
	TextureSampleTypeUint              TextureSampleType = 0x00000005
)

func (v TextureSampleType) String() string {
	switch v {
	case TextureSampleTypeUndefined:
		return "undefined"
	case TextureSampleTypeFloat:
		return "float"
	case TextureSampleTypeUnfilterableFloat:
		return "unfilterable-float"
	case TextureSampleTypeDepth:
		return "depth"
	case TextureSampleTypeSint:
		return "sint"
	case TextureSampleTypeUint:
		return "uint"
	default:
		return ""
	}
}

type TextureViewDimension uint32

const (
	TextureViewDimensionUndefined TextureViewDimension = 0x00000000
	TextureViewDimension1D        TextureViewDimension = 0x00000001
	TextureViewDimension2D        TextureViewDimension = 0x00000002
	TextureViewDimension2DArray   TextureViewDimension = 0x00000003
	TextureViewDimensionCube      TextureViewDimension = 0x00000004
	TextureViewDimensionCubeArray TextureViewDimension = 0x00000005
	TextureViewDimension3D        TextureViewDimension = 0x00000006
)

func (v TextureViewDimension) String() string {
	switch v {
	case TextureViewDimensionUndefined:
		return "undefined"
	case TextureViewDimension1D:
		return "1d"
	case TextureViewDimension2D:
		return "2d"
	case TextureViewDimension2DArray:
		return "2d-array"
	case TextureViewDimensionCube:
		return "cube"
	case TextureViewDimensionCubeArray:
		return "cube-array"
	case TextureViewDimension3D:
		return "3d"
	default:
		return ""
	}
}

type StorageTextureAccess uint32

const (
	StorageTextureAccessUndefined StorageTextureAccess = 0x00000000
	StorageTextureAccessWriteOnly StorageTextureAccess = 0x00000001
	StorageTextureAccessReadOnly  StorageTextureAccess = 0x00000002
	StorageTextureAccessReadWrite StorageTextureAccess = 0x00000003
)

func (v StorageTextureAccess) String() string {
	switch v {
	case StorageTextureAccessUndefined:
		return "undefined"
	case StorageTextureAccessWriteOnly:
		return "write-only"
	case StorageTextureAccessReadOnly:
		return "read-only"
	case StorageTextureAccessReadWrite:
		return "read-write"
	default:
		return ""
	}
}

type FeatureName uint32

const (
	FeatureNameUndefined                                               FeatureName = 0x00000000
	FeatureNameDepthClipControl                                        FeatureName = 0x00000001
	FeatureNameDepth32FloatStencil8                                    FeatureName = 0x00000002
	FeatureNameTimestampQuery                                          FeatureName = 0x00000003
	FeatureNameTextureCompressionBC                                    FeatureName = 0x00000004
	FeatureNameTextureCompressionETC2                                  FeatureName = 0x00000005
	FeatureNameTextureCompressionASTC                                  FeatureName = 0x00000006
	FeatureNameIndirectFirstInstance                                   FeatureName = 0x00000007
	FeatureNameShaderF16                                               FeatureName = 0x00000008
	FeatureNameRG11B10UfloatRenderable                                 FeatureName = 0x00000009
	FeatureNameBGRA8UnormStorage                                       FeatureName = 0x0000000a
	FeatureNameFloat32Filterable                                       FeatureName = 0x0000000b
	NativeFeaturePushConstants                                         FeatureName = 0x00030001
	NativeFeatureTextureAdapterSpecificFormatFeatures                  FeatureName = 0x00030002
	NativeFeatureMultiDrawIndirect                                     FeatureName = 0x00030003
	NativeFeatureMultiDrawIndirectCount                                FeatureName = 0x00030004
	NativeFeatureVertexWritableStorage                                 FeatureName = 0x00030005
	NativeFeatureTextureBindingArray                                   FeatureName = 0x00030006
	NativeFeatureSampledTextureAndStorageBufferArrayNonUniformIndexing FeatureName = 0x00030007
	NativeFeaturePipelineStatisticsQuery                               FeatureName = 0x00030008
	NativeFeatureStorageResourceBindingArray                           FeatureName = 0x00030009
	NativeFeaturePartiallyBoundBindingArray                            FeatureName = 0x0003000a
	NativeFeatureTextureFormat16bitNorm                                FeatureName = 0x0003000b
	NativeFeatureTextureCompressionAstcHdr                             FeatureName = 0x0003000c
	NativeFeatureMappablePrimaryBuffers                                FeatureName = 0x0003000e
	NativeFeatureBufferBindingArray                                    FeatureName = 0x0003000f
	NativeFeatureUniformBufferAndStorageTextureArrayNonUniformIndexing FeatureName = 0x00030010
	NativeFeatureVertexAttribute64bit                                  FeatureName = 0x00030019
	NativeFeatureShaderUnusedVertexOutput                              FeatureName = 0x0003001a
	NativeFeatureTextureFormatNv12                                     FeatureName = 0x0003001b
	NativeFeatureRayTracingAccelerationStructure                       FeatureName = 0x0003001c
	NativeFeatureRayQuery                                              FeatureName = 0x0003001d
	NativeFeatureShaderF64                                             FeatureName = 0x0003001e
	NativeFeatureShaderI16                                             FeatureName = 0x0003001f
	NativeFeatureShaderPrimitiveIndex                                  FeatureName = 0x00030020
	NativeFeatureShaderEarlyDepthTest                                  FeatureName = 0x00030021
)

func (v FeatureName) String() string {
	switch v {
	case FeatureNameUndefined:
		return "undefined"
	case FeatureNameDepthClipControl:
		return "depth-clip-control"
	case FeatureNameDepth32FloatStencil8:
		return "depth32float-stencil8"
	case FeatureNameTimestampQuery:
		return "timestamp-query"
	case FeatureNameTextureCompressionBC:
		return "texture-compression-bc"
	case FeatureNameTextureCompressionETC2:
		return "texture-compression-etc2"
	case FeatureNameTextureCompressionASTC:
		return "texture-compression-astc"
	case FeatureNameIndirectFirstInstance:
		return "indirect-first-instance"
	case FeatureNameShaderF16:
		return "shader-f16"
	case FeatureNameRG11B10UfloatRenderable:
		return "rg11b10ufloat-renderable"
	case FeatureNameBGRA8UnormStorage:
		return "bgra8unorm-storage"
	case FeatureNameFloat32Filterable:
		return "float32filterable"
	case NativeFeaturePushConstants:
		return "native-feature-push-constants"
	case NativeFeatureTextureAdapterSpecificFormatFeatures:
		return "native-feature-texture-adapter-specific-format-features"
	case NativeFeatureMultiDrawIndirect:
		return "native-feature-multi-draw-indirect"
	case NativeFeatureMultiDrawIndirectCount:
		return "native-feature-multi-draw-indirect-count"
	case NativeFeatureVertexWritableStorage:
		return "native-feature-vertex-writable-storage"
	case NativeFeatureTextureBindingArray:
		return "native-feature-texture-binding-array"
	case NativeFeatureSampledTextureAndStorageBufferArrayNonUniformIndexing:
		return "native-feature-sampled-texture-and-storage-buffer-array-non-uniform-indexing"
	case NativeFeaturePipelineStatisticsQuery:
		return "native-feature-pipeline-statistics-query"
	case NativeFeatureStorageResourceBindingArray:
		return "native-feature-storage-resource-binding-array"
	case NativeFeaturePartiallyBoundBindingArray:
		return "native-feature-partially-bound-binding-array"
	case NativeFeatureTextureFormat16bitNorm:
		return "native-feature-texture-format16bit-norm"
	case NativeFeatureTextureCompressionAstcHdr:
		return "native-feature-texture-compression-astc-hdr"
	case NativeFeatureMappablePrimaryBuffers:
		return "native-feature-mappable-primary-buffers"
	case NativeFeatureBufferBindingArray:
		return "native-feature-buffer-binding-array"
	case NativeFeatureUniformBufferAndStorageTextureArrayNonUniformIndexing:
		return "native-feature-uniform-buffer-and-storage-texture-array-non-uniform-indexing"
	case NativeFeatureVertexAttribute64bit:
		return "native-feature-vertex-attribute64bit"
	case NativeFeatureShaderUnusedVertexOutput:
		return "native-feature-shader-unused-vertex-output"
	case NativeFeatureTextureFormatNv12:
		return "native-feature-texture-format-nv12"
	case NativeFeatureRayTracingAccelerationStructure:
		return "native-feature-ray-tracing-acceleration-structure"
	case NativeFeatureRayQuery:
		return "native-feature-ray-query"
	case NativeFeatureShaderF64:
		return "native-feature-shader-f64"
	case NativeFeatureShaderI16:
		return "native-feature-shader-i16"
	case NativeFeatureShaderPrimitiveIndex:
		return "native-feature-shader-primitive-index"
	case NativeFeatureShaderEarlyDepthTest:
		return "native-feature-shader-early-depth-test"
	default:
		return ""
	}
}

type BackendType uint32

const (
	BackendTypeUndefined BackendType = 0x00000000
	BackendTypeNull      BackendType = 0x00000001
	BackendTypeWebGPU    BackendType = 0x00000002
	BackendTypeD3D11     BackendType = 0x00000003
	BackendTypeD3D12     BackendType = 0x00000004
	BackendTypeMetal     BackendType = 0x00000005
	BackendTypeVulkan    BackendType = 0x00000006
	BackendTypeOpenGL    BackendType = 0x00000007
	BackendTypeOpenGLES  BackendType = 0x00000008
)

func (v BackendType) String() string {
	switch v {
	case BackendTypeUndefined:
		return "undefined"
	case BackendTypeNull:
		return "null"
	case BackendTypeWebGPU:
		return "web-gpu"
	case BackendTypeD3D11:
		return "d3d11"
	case BackendTypeD3D12:
		return "d3d12"
	case BackendTypeMetal:
		return "metal"
	case BackendTypeVulkan:
		return "vulkan"
	case BackendTypeOpenGL:
		return "open-gl"
	case BackendTypeOpenGLES:
		return "open-gles"
	default:
		return ""
	}
}
