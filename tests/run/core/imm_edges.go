// Integer operations with edge constants (minimum, maximum, -1, the 12-bit and 24-bit immediate
// limits, 2^(w-1)) at every width: add, sub, and, or, xor and the ordered compares. tier0 on arm64 once
// dropped x - (1<<63): the immediate selection negated the constant in int64, which overflows.
package main

var in_int8 = []int8{int8(-128), int8(-127), int8(-1), int8(0), int8(1), int8(2), int8(126), int8(127)}

//go:noinline
func f0(x int8) int8 { return x + int8(-128) }
//go:noinline
func f1(x int8) int8 { return x - int8(-128) }
//go:noinline
func f2(x int8) int8 { return x & int8(-128) }
//go:noinline
func f3(x int8) int8 { return x | int8(-128) }
//go:noinline
func f4(x int8) int8 { return x ^ int8(-128) }
//go:noinline
func f5(x int8) (bool, bool, bool) { return x < int8(-128), x >= int8(-128), x == int8(-128) }
//go:noinline
func f6(x int8) int8 { return x + int8(-127) }
//go:noinline
func f7(x int8) int8 { return x - int8(-127) }
//go:noinline
func f8(x int8) int8 { return x & int8(-127) }
//go:noinline
func f9(x int8) int8 { return x | int8(-127) }
//go:noinline
func f10(x int8) int8 { return x ^ int8(-127) }
//go:noinline
func f11(x int8) (bool, bool, bool) { return x < int8(-127), x >= int8(-127), x == int8(-127) }
//go:noinline
func f12(x int8) int8 { return x + int8(-1) }
//go:noinline
func f13(x int8) int8 { return x - int8(-1) }
//go:noinline
func f14(x int8) int8 { return x & int8(-1) }
//go:noinline
func f15(x int8) int8 { return x | int8(-1) }
//go:noinline
func f16(x int8) int8 { return x ^ int8(-1) }
//go:noinline
func f17(x int8) (bool, bool, bool) { return x < int8(-1), x >= int8(-1), x == int8(-1) }
//go:noinline
func f18(x int8) int8 { return x + int8(0) }
//go:noinline
func f19(x int8) int8 { return x - int8(0) }
//go:noinline
func f20(x int8) int8 { return x & int8(0) }
//go:noinline
func f21(x int8) int8 { return x | int8(0) }
//go:noinline
func f22(x int8) int8 { return x ^ int8(0) }
//go:noinline
func f23(x int8) (bool, bool, bool) { return x < int8(0), x >= int8(0), x == int8(0) }
//go:noinline
func f24(x int8) int8 { return x + int8(1) }
//go:noinline
func f25(x int8) int8 { return x - int8(1) }
//go:noinline
func f26(x int8) int8 { return x & int8(1) }
//go:noinline
func f27(x int8) int8 { return x | int8(1) }
//go:noinline
func f28(x int8) int8 { return x ^ int8(1) }
//go:noinline
func f29(x int8) (bool, bool, bool) { return x < int8(1), x >= int8(1), x == int8(1) }
//go:noinline
func f30(x int8) int8 { return x + int8(2) }
//go:noinline
func f31(x int8) int8 { return x - int8(2) }
//go:noinline
func f32(x int8) int8 { return x & int8(2) }
//go:noinline
func f33(x int8) int8 { return x | int8(2) }
//go:noinline
func f34(x int8) int8 { return x ^ int8(2) }
//go:noinline
func f35(x int8) (bool, bool, bool) { return x < int8(2), x >= int8(2), x == int8(2) }
//go:noinline
func f36(x int8) int8 { return x + int8(126) }
//go:noinline
func f37(x int8) int8 { return x - int8(126) }
//go:noinline
func f38(x int8) int8 { return x & int8(126) }
//go:noinline
func f39(x int8) int8 { return x | int8(126) }
//go:noinline
func f40(x int8) int8 { return x ^ int8(126) }
//go:noinline
func f41(x int8) (bool, bool, bool) { return x < int8(126), x >= int8(126), x == int8(126) }
//go:noinline
func f42(x int8) int8 { return x + int8(127) }
//go:noinline
func f43(x int8) int8 { return x - int8(127) }
//go:noinline
func f44(x int8) int8 { return x & int8(127) }
//go:noinline
func f45(x int8) int8 { return x | int8(127) }
//go:noinline
func f46(x int8) int8 { return x ^ int8(127) }
//go:noinline
func f47(x int8) (bool, bool, bool) { return x < int8(127), x >= int8(127), x == int8(127) }

var in_int16 = []int16{int16(-32768), int16(-32767), int16(-1), int16(0), int16(1), int16(2), int16(4095), int16(4096), int16(4097), int16(32766), int16(32767), int16(-4096), int16(-4095)}

//go:noinline
func f48(x int16) int16 { return x + int16(-32768) }
//go:noinline
func f49(x int16) int16 { return x - int16(-32768) }
//go:noinline
func f50(x int16) int16 { return x & int16(-32768) }
//go:noinline
func f51(x int16) int16 { return x | int16(-32768) }
//go:noinline
func f52(x int16) int16 { return x ^ int16(-32768) }
//go:noinline
func f53(x int16) (bool, bool, bool) { return x < int16(-32768), x >= int16(-32768), x == int16(-32768) }
//go:noinline
func f54(x int16) int16 { return x + int16(-32767) }
//go:noinline
func f55(x int16) int16 { return x - int16(-32767) }
//go:noinline
func f56(x int16) int16 { return x & int16(-32767) }
//go:noinline
func f57(x int16) int16 { return x | int16(-32767) }
//go:noinline
func f58(x int16) int16 { return x ^ int16(-32767) }
//go:noinline
func f59(x int16) (bool, bool, bool) { return x < int16(-32767), x >= int16(-32767), x == int16(-32767) }
//go:noinline
func f60(x int16) int16 { return x + int16(-1) }
//go:noinline
func f61(x int16) int16 { return x - int16(-1) }
//go:noinline
func f62(x int16) int16 { return x & int16(-1) }
//go:noinline
func f63(x int16) int16 { return x | int16(-1) }
//go:noinline
func f64(x int16) int16 { return x ^ int16(-1) }
//go:noinline
func f65(x int16) (bool, bool, bool) { return x < int16(-1), x >= int16(-1), x == int16(-1) }
//go:noinline
func f66(x int16) int16 { return x + int16(0) }
//go:noinline
func f67(x int16) int16 { return x - int16(0) }
//go:noinline
func f68(x int16) int16 { return x & int16(0) }
//go:noinline
func f69(x int16) int16 { return x | int16(0) }
//go:noinline
func f70(x int16) int16 { return x ^ int16(0) }
//go:noinline
func f71(x int16) (bool, bool, bool) { return x < int16(0), x >= int16(0), x == int16(0) }
//go:noinline
func f72(x int16) int16 { return x + int16(1) }
//go:noinline
func f73(x int16) int16 { return x - int16(1) }
//go:noinline
func f74(x int16) int16 { return x & int16(1) }
//go:noinline
func f75(x int16) int16 { return x | int16(1) }
//go:noinline
func f76(x int16) int16 { return x ^ int16(1) }
//go:noinline
func f77(x int16) (bool, bool, bool) { return x < int16(1), x >= int16(1), x == int16(1) }
//go:noinline
func f78(x int16) int16 { return x + int16(2) }
//go:noinline
func f79(x int16) int16 { return x - int16(2) }
//go:noinline
func f80(x int16) int16 { return x & int16(2) }
//go:noinline
func f81(x int16) int16 { return x | int16(2) }
//go:noinline
func f82(x int16) int16 { return x ^ int16(2) }
//go:noinline
func f83(x int16) (bool, bool, bool) { return x < int16(2), x >= int16(2), x == int16(2) }
//go:noinline
func f84(x int16) int16 { return x + int16(4095) }
//go:noinline
func f85(x int16) int16 { return x - int16(4095) }
//go:noinline
func f86(x int16) int16 { return x & int16(4095) }
//go:noinline
func f87(x int16) int16 { return x | int16(4095) }
//go:noinline
func f88(x int16) int16 { return x ^ int16(4095) }
//go:noinline
func f89(x int16) (bool, bool, bool) { return x < int16(4095), x >= int16(4095), x == int16(4095) }
//go:noinline
func f90(x int16) int16 { return x + int16(4096) }
//go:noinline
func f91(x int16) int16 { return x - int16(4096) }
//go:noinline
func f92(x int16) int16 { return x & int16(4096) }
//go:noinline
func f93(x int16) int16 { return x | int16(4096) }
//go:noinline
func f94(x int16) int16 { return x ^ int16(4096) }
//go:noinline
func f95(x int16) (bool, bool, bool) { return x < int16(4096), x >= int16(4096), x == int16(4096) }
//go:noinline
func f96(x int16) int16 { return x + int16(4097) }
//go:noinline
func f97(x int16) int16 { return x - int16(4097) }
//go:noinline
func f98(x int16) int16 { return x & int16(4097) }
//go:noinline
func f99(x int16) int16 { return x | int16(4097) }
//go:noinline
func f100(x int16) int16 { return x ^ int16(4097) }
//go:noinline
func f101(x int16) (bool, bool, bool) { return x < int16(4097), x >= int16(4097), x == int16(4097) }
//go:noinline
func f102(x int16) int16 { return x + int16(32766) }
//go:noinline
func f103(x int16) int16 { return x - int16(32766) }
//go:noinline
func f104(x int16) int16 { return x & int16(32766) }
//go:noinline
func f105(x int16) int16 { return x | int16(32766) }
//go:noinline
func f106(x int16) int16 { return x ^ int16(32766) }
//go:noinline
func f107(x int16) (bool, bool, bool) { return x < int16(32766), x >= int16(32766), x == int16(32766) }
//go:noinline
func f108(x int16) int16 { return x + int16(32767) }
//go:noinline
func f109(x int16) int16 { return x - int16(32767) }
//go:noinline
func f110(x int16) int16 { return x & int16(32767) }
//go:noinline
func f111(x int16) int16 { return x | int16(32767) }
//go:noinline
func f112(x int16) int16 { return x ^ int16(32767) }
//go:noinline
func f113(x int16) (bool, bool, bool) { return x < int16(32767), x >= int16(32767), x == int16(32767) }
//go:noinline
func f114(x int16) int16 { return x + int16(-4096) }
//go:noinline
func f115(x int16) int16 { return x - int16(-4096) }
//go:noinline
func f116(x int16) int16 { return x & int16(-4096) }
//go:noinline
func f117(x int16) int16 { return x | int16(-4096) }
//go:noinline
func f118(x int16) int16 { return x ^ int16(-4096) }
//go:noinline
func f119(x int16) (bool, bool, bool) { return x < int16(-4096), x >= int16(-4096), x == int16(-4096) }
//go:noinline
func f120(x int16) int16 { return x + int16(-4095) }
//go:noinline
func f121(x int16) int16 { return x - int16(-4095) }
//go:noinline
func f122(x int16) int16 { return x & int16(-4095) }
//go:noinline
func f123(x int16) int16 { return x | int16(-4095) }
//go:noinline
func f124(x int16) int16 { return x ^ int16(-4095) }
//go:noinline
func f125(x int16) (bool, bool, bool) { return x < int16(-4095), x >= int16(-4095), x == int16(-4095) }

var in_int32 = []int32{int32(-2147483648), int32(-2147483647), int32(-1), int32(0), int32(1), int32(2), int32(4095), int32(4096), int32(4097), int32(16773120), int32(16777216), int32(2147483646), int32(2147483647), int32(-4096), int32(-4095)}

//go:noinline
func f126(x int32) int32 { return x + int32(-2147483648) }
//go:noinline
func f127(x int32) int32 { return x - int32(-2147483648) }
//go:noinline
func f128(x int32) int32 { return x & int32(-2147483648) }
//go:noinline
func f129(x int32) int32 { return x | int32(-2147483648) }
//go:noinline
func f130(x int32) int32 { return x ^ int32(-2147483648) }
//go:noinline
func f131(x int32) (bool, bool, bool) { return x < int32(-2147483648), x >= int32(-2147483648), x == int32(-2147483648) }
//go:noinline
func f132(x int32) int32 { return x + int32(-2147483647) }
//go:noinline
func f133(x int32) int32 { return x - int32(-2147483647) }
//go:noinline
func f134(x int32) int32 { return x & int32(-2147483647) }
//go:noinline
func f135(x int32) int32 { return x | int32(-2147483647) }
//go:noinline
func f136(x int32) int32 { return x ^ int32(-2147483647) }
//go:noinline
func f137(x int32) (bool, bool, bool) { return x < int32(-2147483647), x >= int32(-2147483647), x == int32(-2147483647) }
//go:noinline
func f138(x int32) int32 { return x + int32(-1) }
//go:noinline
func f139(x int32) int32 { return x - int32(-1) }
//go:noinline
func f140(x int32) int32 { return x & int32(-1) }
//go:noinline
func f141(x int32) int32 { return x | int32(-1) }
//go:noinline
func f142(x int32) int32 { return x ^ int32(-1) }
//go:noinline
func f143(x int32) (bool, bool, bool) { return x < int32(-1), x >= int32(-1), x == int32(-1) }
//go:noinline
func f144(x int32) int32 { return x + int32(0) }
//go:noinline
func f145(x int32) int32 { return x - int32(0) }
//go:noinline
func f146(x int32) int32 { return x & int32(0) }
//go:noinline
func f147(x int32) int32 { return x | int32(0) }
//go:noinline
func f148(x int32) int32 { return x ^ int32(0) }
//go:noinline
func f149(x int32) (bool, bool, bool) { return x < int32(0), x >= int32(0), x == int32(0) }
//go:noinline
func f150(x int32) int32 { return x + int32(1) }
//go:noinline
func f151(x int32) int32 { return x - int32(1) }
//go:noinline
func f152(x int32) int32 { return x & int32(1) }
//go:noinline
func f153(x int32) int32 { return x | int32(1) }
//go:noinline
func f154(x int32) int32 { return x ^ int32(1) }
//go:noinline
func f155(x int32) (bool, bool, bool) { return x < int32(1), x >= int32(1), x == int32(1) }
//go:noinline
func f156(x int32) int32 { return x + int32(2) }
//go:noinline
func f157(x int32) int32 { return x - int32(2) }
//go:noinline
func f158(x int32) int32 { return x & int32(2) }
//go:noinline
func f159(x int32) int32 { return x | int32(2) }
//go:noinline
func f160(x int32) int32 { return x ^ int32(2) }
//go:noinline
func f161(x int32) (bool, bool, bool) { return x < int32(2), x >= int32(2), x == int32(2) }
//go:noinline
func f162(x int32) int32 { return x + int32(4095) }
//go:noinline
func f163(x int32) int32 { return x - int32(4095) }
//go:noinline
func f164(x int32) int32 { return x & int32(4095) }
//go:noinline
func f165(x int32) int32 { return x | int32(4095) }
//go:noinline
func f166(x int32) int32 { return x ^ int32(4095) }
//go:noinline
func f167(x int32) (bool, bool, bool) { return x < int32(4095), x >= int32(4095), x == int32(4095) }
//go:noinline
func f168(x int32) int32 { return x + int32(4096) }
//go:noinline
func f169(x int32) int32 { return x - int32(4096) }
//go:noinline
func f170(x int32) int32 { return x & int32(4096) }
//go:noinline
func f171(x int32) int32 { return x | int32(4096) }
//go:noinline
func f172(x int32) int32 { return x ^ int32(4096) }
//go:noinline
func f173(x int32) (bool, bool, bool) { return x < int32(4096), x >= int32(4096), x == int32(4096) }
//go:noinline
func f174(x int32) int32 { return x + int32(4097) }
//go:noinline
func f175(x int32) int32 { return x - int32(4097) }
//go:noinline
func f176(x int32) int32 { return x & int32(4097) }
//go:noinline
func f177(x int32) int32 { return x | int32(4097) }
//go:noinline
func f178(x int32) int32 { return x ^ int32(4097) }
//go:noinline
func f179(x int32) (bool, bool, bool) { return x < int32(4097), x >= int32(4097), x == int32(4097) }
//go:noinline
func f180(x int32) int32 { return x + int32(16773120) }
//go:noinline
func f181(x int32) int32 { return x - int32(16773120) }
//go:noinline
func f182(x int32) int32 { return x & int32(16773120) }
//go:noinline
func f183(x int32) int32 { return x | int32(16773120) }
//go:noinline
func f184(x int32) int32 { return x ^ int32(16773120) }
//go:noinline
func f185(x int32) (bool, bool, bool) { return x < int32(16773120), x >= int32(16773120), x == int32(16773120) }
//go:noinline
func f186(x int32) int32 { return x + int32(16777216) }
//go:noinline
func f187(x int32) int32 { return x - int32(16777216) }
//go:noinline
func f188(x int32) int32 { return x & int32(16777216) }
//go:noinline
func f189(x int32) int32 { return x | int32(16777216) }
//go:noinline
func f190(x int32) int32 { return x ^ int32(16777216) }
//go:noinline
func f191(x int32) (bool, bool, bool) { return x < int32(16777216), x >= int32(16777216), x == int32(16777216) }
//go:noinline
func f192(x int32) int32 { return x + int32(2147483646) }
//go:noinline
func f193(x int32) int32 { return x - int32(2147483646) }
//go:noinline
func f194(x int32) int32 { return x & int32(2147483646) }
//go:noinline
func f195(x int32) int32 { return x | int32(2147483646) }
//go:noinline
func f196(x int32) int32 { return x ^ int32(2147483646) }
//go:noinline
func f197(x int32) (bool, bool, bool) { return x < int32(2147483646), x >= int32(2147483646), x == int32(2147483646) }
//go:noinline
func f198(x int32) int32 { return x + int32(2147483647) }
//go:noinline
func f199(x int32) int32 { return x - int32(2147483647) }
//go:noinline
func f200(x int32) int32 { return x & int32(2147483647) }
//go:noinline
func f201(x int32) int32 { return x | int32(2147483647) }
//go:noinline
func f202(x int32) int32 { return x ^ int32(2147483647) }
//go:noinline
func f203(x int32) (bool, bool, bool) { return x < int32(2147483647), x >= int32(2147483647), x == int32(2147483647) }
//go:noinline
func f204(x int32) int32 { return x + int32(-4096) }
//go:noinline
func f205(x int32) int32 { return x - int32(-4096) }
//go:noinline
func f206(x int32) int32 { return x & int32(-4096) }
//go:noinline
func f207(x int32) int32 { return x | int32(-4096) }
//go:noinline
func f208(x int32) int32 { return x ^ int32(-4096) }
//go:noinline
func f209(x int32) (bool, bool, bool) { return x < int32(-4096), x >= int32(-4096), x == int32(-4096) }
//go:noinline
func f210(x int32) int32 { return x + int32(-4095) }
//go:noinline
func f211(x int32) int32 { return x - int32(-4095) }
//go:noinline
func f212(x int32) int32 { return x & int32(-4095) }
//go:noinline
func f213(x int32) int32 { return x | int32(-4095) }
//go:noinline
func f214(x int32) int32 { return x ^ int32(-4095) }
//go:noinline
func f215(x int32) (bool, bool, bool) { return x < int32(-4095), x >= int32(-4095), x == int32(-4095) }

var in_int64 = []int64{int64(-9223372036854775808), int64(-9223372036854775807), int64(-1), int64(0), int64(1), int64(2), int64(4095), int64(4096), int64(4097), int64(16773120), int64(16777216), int64(9223372036854775806), int64(9223372036854775807), int64(-4096), int64(-4095)}

//go:noinline
func f216(x int64) int64 { return x + int64(-9223372036854775808) }
//go:noinline
func f217(x int64) int64 { return x - int64(-9223372036854775808) }
//go:noinline
func f218(x int64) int64 { return x & int64(-9223372036854775808) }
//go:noinline
func f219(x int64) int64 { return x | int64(-9223372036854775808) }
//go:noinline
func f220(x int64) int64 { return x ^ int64(-9223372036854775808) }
//go:noinline
func f221(x int64) (bool, bool, bool) { return x < int64(-9223372036854775808), x >= int64(-9223372036854775808), x == int64(-9223372036854775808) }
//go:noinline
func f222(x int64) int64 { return x + int64(-9223372036854775807) }
//go:noinline
func f223(x int64) int64 { return x - int64(-9223372036854775807) }
//go:noinline
func f224(x int64) int64 { return x & int64(-9223372036854775807) }
//go:noinline
func f225(x int64) int64 { return x | int64(-9223372036854775807) }
//go:noinline
func f226(x int64) int64 { return x ^ int64(-9223372036854775807) }
//go:noinline
func f227(x int64) (bool, bool, bool) { return x < int64(-9223372036854775807), x >= int64(-9223372036854775807), x == int64(-9223372036854775807) }
//go:noinline
func f228(x int64) int64 { return x + int64(-1) }
//go:noinline
func f229(x int64) int64 { return x - int64(-1) }
//go:noinline
func f230(x int64) int64 { return x & int64(-1) }
//go:noinline
func f231(x int64) int64 { return x | int64(-1) }
//go:noinline
func f232(x int64) int64 { return x ^ int64(-1) }
//go:noinline
func f233(x int64) (bool, bool, bool) { return x < int64(-1), x >= int64(-1), x == int64(-1) }
//go:noinline
func f234(x int64) int64 { return x + int64(0) }
//go:noinline
func f235(x int64) int64 { return x - int64(0) }
//go:noinline
func f236(x int64) int64 { return x & int64(0) }
//go:noinline
func f237(x int64) int64 { return x | int64(0) }
//go:noinline
func f238(x int64) int64 { return x ^ int64(0) }
//go:noinline
func f239(x int64) (bool, bool, bool) { return x < int64(0), x >= int64(0), x == int64(0) }
//go:noinline
func f240(x int64) int64 { return x + int64(1) }
//go:noinline
func f241(x int64) int64 { return x - int64(1) }
//go:noinline
func f242(x int64) int64 { return x & int64(1) }
//go:noinline
func f243(x int64) int64 { return x | int64(1) }
//go:noinline
func f244(x int64) int64 { return x ^ int64(1) }
//go:noinline
func f245(x int64) (bool, bool, bool) { return x < int64(1), x >= int64(1), x == int64(1) }
//go:noinline
func f246(x int64) int64 { return x + int64(2) }
//go:noinline
func f247(x int64) int64 { return x - int64(2) }
//go:noinline
func f248(x int64) int64 { return x & int64(2) }
//go:noinline
func f249(x int64) int64 { return x | int64(2) }
//go:noinline
func f250(x int64) int64 { return x ^ int64(2) }
//go:noinline
func f251(x int64) (bool, bool, bool) { return x < int64(2), x >= int64(2), x == int64(2) }
//go:noinline
func f252(x int64) int64 { return x + int64(4095) }
//go:noinline
func f253(x int64) int64 { return x - int64(4095) }
//go:noinline
func f254(x int64) int64 { return x & int64(4095) }
//go:noinline
func f255(x int64) int64 { return x | int64(4095) }
//go:noinline
func f256(x int64) int64 { return x ^ int64(4095) }
//go:noinline
func f257(x int64) (bool, bool, bool) { return x < int64(4095), x >= int64(4095), x == int64(4095) }
//go:noinline
func f258(x int64) int64 { return x + int64(4096) }
//go:noinline
func f259(x int64) int64 { return x - int64(4096) }
//go:noinline
func f260(x int64) int64 { return x & int64(4096) }
//go:noinline
func f261(x int64) int64 { return x | int64(4096) }
//go:noinline
func f262(x int64) int64 { return x ^ int64(4096) }
//go:noinline
func f263(x int64) (bool, bool, bool) { return x < int64(4096), x >= int64(4096), x == int64(4096) }
//go:noinline
func f264(x int64) int64 { return x + int64(4097) }
//go:noinline
func f265(x int64) int64 { return x - int64(4097) }
//go:noinline
func f266(x int64) int64 { return x & int64(4097) }
//go:noinline
func f267(x int64) int64 { return x | int64(4097) }
//go:noinline
func f268(x int64) int64 { return x ^ int64(4097) }
//go:noinline
func f269(x int64) (bool, bool, bool) { return x < int64(4097), x >= int64(4097), x == int64(4097) }
//go:noinline
func f270(x int64) int64 { return x + int64(16773120) }
//go:noinline
func f271(x int64) int64 { return x - int64(16773120) }
//go:noinline
func f272(x int64) int64 { return x & int64(16773120) }
//go:noinline
func f273(x int64) int64 { return x | int64(16773120) }
//go:noinline
func f274(x int64) int64 { return x ^ int64(16773120) }
//go:noinline
func f275(x int64) (bool, bool, bool) { return x < int64(16773120), x >= int64(16773120), x == int64(16773120) }
//go:noinline
func f276(x int64) int64 { return x + int64(16777216) }
//go:noinline
func f277(x int64) int64 { return x - int64(16777216) }
//go:noinline
func f278(x int64) int64 { return x & int64(16777216) }
//go:noinline
func f279(x int64) int64 { return x | int64(16777216) }
//go:noinline
func f280(x int64) int64 { return x ^ int64(16777216) }
//go:noinline
func f281(x int64) (bool, bool, bool) { return x < int64(16777216), x >= int64(16777216), x == int64(16777216) }
//go:noinline
func f282(x int64) int64 { return x + int64(9223372036854775806) }
//go:noinline
func f283(x int64) int64 { return x - int64(9223372036854775806) }
//go:noinline
func f284(x int64) int64 { return x & int64(9223372036854775806) }
//go:noinline
func f285(x int64) int64 { return x | int64(9223372036854775806) }
//go:noinline
func f286(x int64) int64 { return x ^ int64(9223372036854775806) }
//go:noinline
func f287(x int64) (bool, bool, bool) { return x < int64(9223372036854775806), x >= int64(9223372036854775806), x == int64(9223372036854775806) }
//go:noinline
func f288(x int64) int64 { return x + int64(9223372036854775807) }
//go:noinline
func f289(x int64) int64 { return x - int64(9223372036854775807) }
//go:noinline
func f290(x int64) int64 { return x & int64(9223372036854775807) }
//go:noinline
func f291(x int64) int64 { return x | int64(9223372036854775807) }
//go:noinline
func f292(x int64) int64 { return x ^ int64(9223372036854775807) }
//go:noinline
func f293(x int64) (bool, bool, bool) { return x < int64(9223372036854775807), x >= int64(9223372036854775807), x == int64(9223372036854775807) }
//go:noinline
func f294(x int64) int64 { return x + int64(-4096) }
//go:noinline
func f295(x int64) int64 { return x - int64(-4096) }
//go:noinline
func f296(x int64) int64 { return x & int64(-4096) }
//go:noinline
func f297(x int64) int64 { return x | int64(-4096) }
//go:noinline
func f298(x int64) int64 { return x ^ int64(-4096) }
//go:noinline
func f299(x int64) (bool, bool, bool) { return x < int64(-4096), x >= int64(-4096), x == int64(-4096) }
//go:noinline
func f300(x int64) int64 { return x + int64(-4095) }
//go:noinline
func f301(x int64) int64 { return x - int64(-4095) }
//go:noinline
func f302(x int64) int64 { return x & int64(-4095) }
//go:noinline
func f303(x int64) int64 { return x | int64(-4095) }
//go:noinline
func f304(x int64) int64 { return x ^ int64(-4095) }
//go:noinline
func f305(x int64) (bool, bool, bool) { return x < int64(-4095), x >= int64(-4095), x == int64(-4095) }

var in_uint8 = []uint8{uint8(0), uint8(1), uint8(2), uint8(254), uint8(255), uint8(128), uint8(127)}

//go:noinline
func f306(x uint8) uint8 { return x + uint8(0) }
//go:noinline
func f307(x uint8) uint8 { return x - uint8(0) }
//go:noinline
func f308(x uint8) uint8 { return x & uint8(0) }
//go:noinline
func f309(x uint8) uint8 { return x | uint8(0) }
//go:noinline
func f310(x uint8) uint8 { return x ^ uint8(0) }
//go:noinline
func f311(x uint8) (bool, bool, bool) { return x < uint8(0), x >= uint8(0), x == uint8(0) }
//go:noinline
func f312(x uint8) uint8 { return x + uint8(1) }
//go:noinline
func f313(x uint8) uint8 { return x - uint8(1) }
//go:noinline
func f314(x uint8) uint8 { return x & uint8(1) }
//go:noinline
func f315(x uint8) uint8 { return x | uint8(1) }
//go:noinline
func f316(x uint8) uint8 { return x ^ uint8(1) }
//go:noinline
func f317(x uint8) (bool, bool, bool) { return x < uint8(1), x >= uint8(1), x == uint8(1) }
//go:noinline
func f318(x uint8) uint8 { return x + uint8(2) }
//go:noinline
func f319(x uint8) uint8 { return x - uint8(2) }
//go:noinline
func f320(x uint8) uint8 { return x & uint8(2) }
//go:noinline
func f321(x uint8) uint8 { return x | uint8(2) }
//go:noinline
func f322(x uint8) uint8 { return x ^ uint8(2) }
//go:noinline
func f323(x uint8) (bool, bool, bool) { return x < uint8(2), x >= uint8(2), x == uint8(2) }
//go:noinline
func f324(x uint8) uint8 { return x + uint8(254) }
//go:noinline
func f325(x uint8) uint8 { return x - uint8(254) }
//go:noinline
func f326(x uint8) uint8 { return x & uint8(254) }
//go:noinline
func f327(x uint8) uint8 { return x | uint8(254) }
//go:noinline
func f328(x uint8) uint8 { return x ^ uint8(254) }
//go:noinline
func f329(x uint8) (bool, bool, bool) { return x < uint8(254), x >= uint8(254), x == uint8(254) }
//go:noinline
func f330(x uint8) uint8 { return x + uint8(255) }
//go:noinline
func f331(x uint8) uint8 { return x - uint8(255) }
//go:noinline
func f332(x uint8) uint8 { return x & uint8(255) }
//go:noinline
func f333(x uint8) uint8 { return x | uint8(255) }
//go:noinline
func f334(x uint8) uint8 { return x ^ uint8(255) }
//go:noinline
func f335(x uint8) (bool, bool, bool) { return x < uint8(255), x >= uint8(255), x == uint8(255) }
//go:noinline
func f336(x uint8) uint8 { return x + uint8(128) }
//go:noinline
func f337(x uint8) uint8 { return x - uint8(128) }
//go:noinline
func f338(x uint8) uint8 { return x & uint8(128) }
//go:noinline
func f339(x uint8) uint8 { return x | uint8(128) }
//go:noinline
func f340(x uint8) uint8 { return x ^ uint8(128) }
//go:noinline
func f341(x uint8) (bool, bool, bool) { return x < uint8(128), x >= uint8(128), x == uint8(128) }
//go:noinline
func f342(x uint8) uint8 { return x + uint8(127) }
//go:noinline
func f343(x uint8) uint8 { return x - uint8(127) }
//go:noinline
func f344(x uint8) uint8 { return x & uint8(127) }
//go:noinline
func f345(x uint8) uint8 { return x | uint8(127) }
//go:noinline
func f346(x uint8) uint8 { return x ^ uint8(127) }
//go:noinline
func f347(x uint8) (bool, bool, bool) { return x < uint8(127), x >= uint8(127), x == uint8(127) }

var in_uint16 = []uint16{uint16(0), uint16(1), uint16(2), uint16(4095), uint16(4096), uint16(4097), uint16(65534), uint16(65535), uint16(32768), uint16(32767)}

//go:noinline
func f348(x uint16) uint16 { return x + uint16(0) }
//go:noinline
func f349(x uint16) uint16 { return x - uint16(0) }
//go:noinline
func f350(x uint16) uint16 { return x & uint16(0) }
//go:noinline
func f351(x uint16) uint16 { return x | uint16(0) }
//go:noinline
func f352(x uint16) uint16 { return x ^ uint16(0) }
//go:noinline
func f353(x uint16) (bool, bool, bool) { return x < uint16(0), x >= uint16(0), x == uint16(0) }
//go:noinline
func f354(x uint16) uint16 { return x + uint16(1) }
//go:noinline
func f355(x uint16) uint16 { return x - uint16(1) }
//go:noinline
func f356(x uint16) uint16 { return x & uint16(1) }
//go:noinline
func f357(x uint16) uint16 { return x | uint16(1) }
//go:noinline
func f358(x uint16) uint16 { return x ^ uint16(1) }
//go:noinline
func f359(x uint16) (bool, bool, bool) { return x < uint16(1), x >= uint16(1), x == uint16(1) }
//go:noinline
func f360(x uint16) uint16 { return x + uint16(2) }
//go:noinline
func f361(x uint16) uint16 { return x - uint16(2) }
//go:noinline
func f362(x uint16) uint16 { return x & uint16(2) }
//go:noinline
func f363(x uint16) uint16 { return x | uint16(2) }
//go:noinline
func f364(x uint16) uint16 { return x ^ uint16(2) }
//go:noinline
func f365(x uint16) (bool, bool, bool) { return x < uint16(2), x >= uint16(2), x == uint16(2) }
//go:noinline
func f366(x uint16) uint16 { return x + uint16(4095) }
//go:noinline
func f367(x uint16) uint16 { return x - uint16(4095) }
//go:noinline
func f368(x uint16) uint16 { return x & uint16(4095) }
//go:noinline
func f369(x uint16) uint16 { return x | uint16(4095) }
//go:noinline
func f370(x uint16) uint16 { return x ^ uint16(4095) }
//go:noinline
func f371(x uint16) (bool, bool, bool) { return x < uint16(4095), x >= uint16(4095), x == uint16(4095) }
//go:noinline
func f372(x uint16) uint16 { return x + uint16(4096) }
//go:noinline
func f373(x uint16) uint16 { return x - uint16(4096) }
//go:noinline
func f374(x uint16) uint16 { return x & uint16(4096) }
//go:noinline
func f375(x uint16) uint16 { return x | uint16(4096) }
//go:noinline
func f376(x uint16) uint16 { return x ^ uint16(4096) }
//go:noinline
func f377(x uint16) (bool, bool, bool) { return x < uint16(4096), x >= uint16(4096), x == uint16(4096) }
//go:noinline
func f378(x uint16) uint16 { return x + uint16(4097) }
//go:noinline
func f379(x uint16) uint16 { return x - uint16(4097) }
//go:noinline
func f380(x uint16) uint16 { return x & uint16(4097) }
//go:noinline
func f381(x uint16) uint16 { return x | uint16(4097) }
//go:noinline
func f382(x uint16) uint16 { return x ^ uint16(4097) }
//go:noinline
func f383(x uint16) (bool, bool, bool) { return x < uint16(4097), x >= uint16(4097), x == uint16(4097) }
//go:noinline
func f384(x uint16) uint16 { return x + uint16(65534) }
//go:noinline
func f385(x uint16) uint16 { return x - uint16(65534) }
//go:noinline
func f386(x uint16) uint16 { return x & uint16(65534) }
//go:noinline
func f387(x uint16) uint16 { return x | uint16(65534) }
//go:noinline
func f388(x uint16) uint16 { return x ^ uint16(65534) }
//go:noinline
func f389(x uint16) (bool, bool, bool) { return x < uint16(65534), x >= uint16(65534), x == uint16(65534) }
//go:noinline
func f390(x uint16) uint16 { return x + uint16(65535) }
//go:noinline
func f391(x uint16) uint16 { return x - uint16(65535) }
//go:noinline
func f392(x uint16) uint16 { return x & uint16(65535) }
//go:noinline
func f393(x uint16) uint16 { return x | uint16(65535) }
//go:noinline
func f394(x uint16) uint16 { return x ^ uint16(65535) }
//go:noinline
func f395(x uint16) (bool, bool, bool) { return x < uint16(65535), x >= uint16(65535), x == uint16(65535) }
//go:noinline
func f396(x uint16) uint16 { return x + uint16(32768) }
//go:noinline
func f397(x uint16) uint16 { return x - uint16(32768) }
//go:noinline
func f398(x uint16) uint16 { return x & uint16(32768) }
//go:noinline
func f399(x uint16) uint16 { return x | uint16(32768) }
//go:noinline
func f400(x uint16) uint16 { return x ^ uint16(32768) }
//go:noinline
func f401(x uint16) (bool, bool, bool) { return x < uint16(32768), x >= uint16(32768), x == uint16(32768) }
//go:noinline
func f402(x uint16) uint16 { return x + uint16(32767) }
//go:noinline
func f403(x uint16) uint16 { return x - uint16(32767) }
//go:noinline
func f404(x uint16) uint16 { return x & uint16(32767) }
//go:noinline
func f405(x uint16) uint16 { return x | uint16(32767) }
//go:noinline
func f406(x uint16) uint16 { return x ^ uint16(32767) }
//go:noinline
func f407(x uint16) (bool, bool, bool) { return x < uint16(32767), x >= uint16(32767), x == uint16(32767) }

var in_uint32 = []uint32{uint32(0), uint32(1), uint32(2), uint32(4095), uint32(4096), uint32(4097), uint32(16773120), uint32(16777216), uint32(4294967294), uint32(4294967295), uint32(2147483648), uint32(2147483647)}

//go:noinline
func f408(x uint32) uint32 { return x + uint32(0) }
//go:noinline
func f409(x uint32) uint32 { return x - uint32(0) }
//go:noinline
func f410(x uint32) uint32 { return x & uint32(0) }
//go:noinline
func f411(x uint32) uint32 { return x | uint32(0) }
//go:noinline
func f412(x uint32) uint32 { return x ^ uint32(0) }
//go:noinline
func f413(x uint32) (bool, bool, bool) { return x < uint32(0), x >= uint32(0), x == uint32(0) }
//go:noinline
func f414(x uint32) uint32 { return x + uint32(1) }
//go:noinline
func f415(x uint32) uint32 { return x - uint32(1) }
//go:noinline
func f416(x uint32) uint32 { return x & uint32(1) }
//go:noinline
func f417(x uint32) uint32 { return x | uint32(1) }
//go:noinline
func f418(x uint32) uint32 { return x ^ uint32(1) }
//go:noinline
func f419(x uint32) (bool, bool, bool) { return x < uint32(1), x >= uint32(1), x == uint32(1) }
//go:noinline
func f420(x uint32) uint32 { return x + uint32(2) }
//go:noinline
func f421(x uint32) uint32 { return x - uint32(2) }
//go:noinline
func f422(x uint32) uint32 { return x & uint32(2) }
//go:noinline
func f423(x uint32) uint32 { return x | uint32(2) }
//go:noinline
func f424(x uint32) uint32 { return x ^ uint32(2) }
//go:noinline
func f425(x uint32) (bool, bool, bool) { return x < uint32(2), x >= uint32(2), x == uint32(2) }
//go:noinline
func f426(x uint32) uint32 { return x + uint32(4095) }
//go:noinline
func f427(x uint32) uint32 { return x - uint32(4095) }
//go:noinline
func f428(x uint32) uint32 { return x & uint32(4095) }
//go:noinline
func f429(x uint32) uint32 { return x | uint32(4095) }
//go:noinline
func f430(x uint32) uint32 { return x ^ uint32(4095) }
//go:noinline
func f431(x uint32) (bool, bool, bool) { return x < uint32(4095), x >= uint32(4095), x == uint32(4095) }
//go:noinline
func f432(x uint32) uint32 { return x + uint32(4096) }
//go:noinline
func f433(x uint32) uint32 { return x - uint32(4096) }
//go:noinline
func f434(x uint32) uint32 { return x & uint32(4096) }
//go:noinline
func f435(x uint32) uint32 { return x | uint32(4096) }
//go:noinline
func f436(x uint32) uint32 { return x ^ uint32(4096) }
//go:noinline
func f437(x uint32) (bool, bool, bool) { return x < uint32(4096), x >= uint32(4096), x == uint32(4096) }
//go:noinline
func f438(x uint32) uint32 { return x + uint32(4097) }
//go:noinline
func f439(x uint32) uint32 { return x - uint32(4097) }
//go:noinline
func f440(x uint32) uint32 { return x & uint32(4097) }
//go:noinline
func f441(x uint32) uint32 { return x | uint32(4097) }
//go:noinline
func f442(x uint32) uint32 { return x ^ uint32(4097) }
//go:noinline
func f443(x uint32) (bool, bool, bool) { return x < uint32(4097), x >= uint32(4097), x == uint32(4097) }
//go:noinline
func f444(x uint32) uint32 { return x + uint32(16773120) }
//go:noinline
func f445(x uint32) uint32 { return x - uint32(16773120) }
//go:noinline
func f446(x uint32) uint32 { return x & uint32(16773120) }
//go:noinline
func f447(x uint32) uint32 { return x | uint32(16773120) }
//go:noinline
func f448(x uint32) uint32 { return x ^ uint32(16773120) }
//go:noinline
func f449(x uint32) (bool, bool, bool) { return x < uint32(16773120), x >= uint32(16773120), x == uint32(16773120) }
//go:noinline
func f450(x uint32) uint32 { return x + uint32(16777216) }
//go:noinline
func f451(x uint32) uint32 { return x - uint32(16777216) }
//go:noinline
func f452(x uint32) uint32 { return x & uint32(16777216) }
//go:noinline
func f453(x uint32) uint32 { return x | uint32(16777216) }
//go:noinline
func f454(x uint32) uint32 { return x ^ uint32(16777216) }
//go:noinline
func f455(x uint32) (bool, bool, bool) { return x < uint32(16777216), x >= uint32(16777216), x == uint32(16777216) }
//go:noinline
func f456(x uint32) uint32 { return x + uint32(4294967294) }
//go:noinline
func f457(x uint32) uint32 { return x - uint32(4294967294) }
//go:noinline
func f458(x uint32) uint32 { return x & uint32(4294967294) }
//go:noinline
func f459(x uint32) uint32 { return x | uint32(4294967294) }
//go:noinline
func f460(x uint32) uint32 { return x ^ uint32(4294967294) }
//go:noinline
func f461(x uint32) (bool, bool, bool) { return x < uint32(4294967294), x >= uint32(4294967294), x == uint32(4294967294) }
//go:noinline
func f462(x uint32) uint32 { return x + uint32(4294967295) }
//go:noinline
func f463(x uint32) uint32 { return x - uint32(4294967295) }
//go:noinline
func f464(x uint32) uint32 { return x & uint32(4294967295) }
//go:noinline
func f465(x uint32) uint32 { return x | uint32(4294967295) }
//go:noinline
func f466(x uint32) uint32 { return x ^ uint32(4294967295) }
//go:noinline
func f467(x uint32) (bool, bool, bool) { return x < uint32(4294967295), x >= uint32(4294967295), x == uint32(4294967295) }
//go:noinline
func f468(x uint32) uint32 { return x + uint32(2147483648) }
//go:noinline
func f469(x uint32) uint32 { return x - uint32(2147483648) }
//go:noinline
func f470(x uint32) uint32 { return x & uint32(2147483648) }
//go:noinline
func f471(x uint32) uint32 { return x | uint32(2147483648) }
//go:noinline
func f472(x uint32) uint32 { return x ^ uint32(2147483648) }
//go:noinline
func f473(x uint32) (bool, bool, bool) { return x < uint32(2147483648), x >= uint32(2147483648), x == uint32(2147483648) }
//go:noinline
func f474(x uint32) uint32 { return x + uint32(2147483647) }
//go:noinline
func f475(x uint32) uint32 { return x - uint32(2147483647) }
//go:noinline
func f476(x uint32) uint32 { return x & uint32(2147483647) }
//go:noinline
func f477(x uint32) uint32 { return x | uint32(2147483647) }
//go:noinline
func f478(x uint32) uint32 { return x ^ uint32(2147483647) }
//go:noinline
func f479(x uint32) (bool, bool, bool) { return x < uint32(2147483647), x >= uint32(2147483647), x == uint32(2147483647) }

var in_uint64 = []uint64{uint64(0), uint64(1), uint64(2), uint64(4095), uint64(4096), uint64(4097), uint64(16773120), uint64(16777216), uint64(18446744073709551614), uint64(18446744073709551615), uint64(9223372036854775808), uint64(9223372036854775807)}

//go:noinline
func f480(x uint64) uint64 { return x + uint64(0) }
//go:noinline
func f481(x uint64) uint64 { return x - uint64(0) }
//go:noinline
func f482(x uint64) uint64 { return x & uint64(0) }
//go:noinline
func f483(x uint64) uint64 { return x | uint64(0) }
//go:noinline
func f484(x uint64) uint64 { return x ^ uint64(0) }
//go:noinline
func f485(x uint64) (bool, bool, bool) { return x < uint64(0), x >= uint64(0), x == uint64(0) }
//go:noinline
func f486(x uint64) uint64 { return x + uint64(1) }
//go:noinline
func f487(x uint64) uint64 { return x - uint64(1) }
//go:noinline
func f488(x uint64) uint64 { return x & uint64(1) }
//go:noinline
func f489(x uint64) uint64 { return x | uint64(1) }
//go:noinline
func f490(x uint64) uint64 { return x ^ uint64(1) }
//go:noinline
func f491(x uint64) (bool, bool, bool) { return x < uint64(1), x >= uint64(1), x == uint64(1) }
//go:noinline
func f492(x uint64) uint64 { return x + uint64(2) }
//go:noinline
func f493(x uint64) uint64 { return x - uint64(2) }
//go:noinline
func f494(x uint64) uint64 { return x & uint64(2) }
//go:noinline
func f495(x uint64) uint64 { return x | uint64(2) }
//go:noinline
func f496(x uint64) uint64 { return x ^ uint64(2) }
//go:noinline
func f497(x uint64) (bool, bool, bool) { return x < uint64(2), x >= uint64(2), x == uint64(2) }
//go:noinline
func f498(x uint64) uint64 { return x + uint64(4095) }
//go:noinline
func f499(x uint64) uint64 { return x - uint64(4095) }
//go:noinline
func f500(x uint64) uint64 { return x & uint64(4095) }
//go:noinline
func f501(x uint64) uint64 { return x | uint64(4095) }
//go:noinline
func f502(x uint64) uint64 { return x ^ uint64(4095) }
//go:noinline
func f503(x uint64) (bool, bool, bool) { return x < uint64(4095), x >= uint64(4095), x == uint64(4095) }
//go:noinline
func f504(x uint64) uint64 { return x + uint64(4096) }
//go:noinline
func f505(x uint64) uint64 { return x - uint64(4096) }
//go:noinline
func f506(x uint64) uint64 { return x & uint64(4096) }
//go:noinline
func f507(x uint64) uint64 { return x | uint64(4096) }
//go:noinline
func f508(x uint64) uint64 { return x ^ uint64(4096) }
//go:noinline
func f509(x uint64) (bool, bool, bool) { return x < uint64(4096), x >= uint64(4096), x == uint64(4096) }
//go:noinline
func f510(x uint64) uint64 { return x + uint64(4097) }
//go:noinline
func f511(x uint64) uint64 { return x - uint64(4097) }
//go:noinline
func f512(x uint64) uint64 { return x & uint64(4097) }
//go:noinline
func f513(x uint64) uint64 { return x | uint64(4097) }
//go:noinline
func f514(x uint64) uint64 { return x ^ uint64(4097) }
//go:noinline
func f515(x uint64) (bool, bool, bool) { return x < uint64(4097), x >= uint64(4097), x == uint64(4097) }
//go:noinline
func f516(x uint64) uint64 { return x + uint64(16773120) }
//go:noinline
func f517(x uint64) uint64 { return x - uint64(16773120) }
//go:noinline
func f518(x uint64) uint64 { return x & uint64(16773120) }
//go:noinline
func f519(x uint64) uint64 { return x | uint64(16773120) }
//go:noinline
func f520(x uint64) uint64 { return x ^ uint64(16773120) }
//go:noinline
func f521(x uint64) (bool, bool, bool) { return x < uint64(16773120), x >= uint64(16773120), x == uint64(16773120) }
//go:noinline
func f522(x uint64) uint64 { return x + uint64(16777216) }
//go:noinline
func f523(x uint64) uint64 { return x - uint64(16777216) }
//go:noinline
func f524(x uint64) uint64 { return x & uint64(16777216) }
//go:noinline
func f525(x uint64) uint64 { return x | uint64(16777216) }
//go:noinline
func f526(x uint64) uint64 { return x ^ uint64(16777216) }
//go:noinline
func f527(x uint64) (bool, bool, bool) { return x < uint64(16777216), x >= uint64(16777216), x == uint64(16777216) }
//go:noinline
func f528(x uint64) uint64 { return x + uint64(18446744073709551614) }
//go:noinline
func f529(x uint64) uint64 { return x - uint64(18446744073709551614) }
//go:noinline
func f530(x uint64) uint64 { return x & uint64(18446744073709551614) }
//go:noinline
func f531(x uint64) uint64 { return x | uint64(18446744073709551614) }
//go:noinline
func f532(x uint64) uint64 { return x ^ uint64(18446744073709551614) }
//go:noinline
func f533(x uint64) (bool, bool, bool) { return x < uint64(18446744073709551614), x >= uint64(18446744073709551614), x == uint64(18446744073709551614) }
//go:noinline
func f534(x uint64) uint64 { return x + uint64(18446744073709551615) }
//go:noinline
func f535(x uint64) uint64 { return x - uint64(18446744073709551615) }
//go:noinline
func f536(x uint64) uint64 { return x & uint64(18446744073709551615) }
//go:noinline
func f537(x uint64) uint64 { return x | uint64(18446744073709551615) }
//go:noinline
func f538(x uint64) uint64 { return x ^ uint64(18446744073709551615) }
//go:noinline
func f539(x uint64) (bool, bool, bool) { return x < uint64(18446744073709551615), x >= uint64(18446744073709551615), x == uint64(18446744073709551615) }
//go:noinline
func f540(x uint64) uint64 { return x + uint64(9223372036854775808) }
//go:noinline
func f541(x uint64) uint64 { return x - uint64(9223372036854775808) }
//go:noinline
func f542(x uint64) uint64 { return x & uint64(9223372036854775808) }
//go:noinline
func f543(x uint64) uint64 { return x | uint64(9223372036854775808) }
//go:noinline
func f544(x uint64) uint64 { return x ^ uint64(9223372036854775808) }
//go:noinline
func f545(x uint64) (bool, bool, bool) { return x < uint64(9223372036854775808), x >= uint64(9223372036854775808), x == uint64(9223372036854775808) }
//go:noinline
func f546(x uint64) uint64 { return x + uint64(9223372036854775807) }
//go:noinline
func f547(x uint64) uint64 { return x - uint64(9223372036854775807) }
//go:noinline
func f548(x uint64) uint64 { return x & uint64(9223372036854775807) }
//go:noinline
func f549(x uint64) uint64 { return x | uint64(9223372036854775807) }
//go:noinline
func f550(x uint64) uint64 { return x ^ uint64(9223372036854775807) }
//go:noinline
func f551(x uint64) (bool, bool, bool) { return x < uint64(9223372036854775807), x >= uint64(9223372036854775807), x == uint64(9223372036854775807) }

func main() {
	for _, x := range in_int8 {
		print(f0(x), " ")
	}
	println("int8 add -128")
	for _, x := range in_int8 {
		print(f1(x), " ")
	}
	println("int8 sub -128")
	for _, x := range in_int8 {
		print(f2(x), " ")
	}
	println("int8 and -128")
	for _, x := range in_int8 {
		print(f3(x), " ")
	}
	println("int8 or -128")
	for _, x := range in_int8 {
		print(f4(x), " ")
	}
	println("int8 xor -128")
	for _, x := range in_int8 {
		a, b, c := f5(x)
		print(a, b, c, " ")
	}
	println("int8 cmp -128")
	for _, x := range in_int8 {
		print(f6(x), " ")
	}
	println("int8 add -127")
	for _, x := range in_int8 {
		print(f7(x), " ")
	}
	println("int8 sub -127")
	for _, x := range in_int8 {
		print(f8(x), " ")
	}
	println("int8 and -127")
	for _, x := range in_int8 {
		print(f9(x), " ")
	}
	println("int8 or -127")
	for _, x := range in_int8 {
		print(f10(x), " ")
	}
	println("int8 xor -127")
	for _, x := range in_int8 {
		a, b, c := f11(x)
		print(a, b, c, " ")
	}
	println("int8 cmp -127")
	for _, x := range in_int8 {
		print(f12(x), " ")
	}
	println("int8 add -1")
	for _, x := range in_int8 {
		print(f13(x), " ")
	}
	println("int8 sub -1")
	for _, x := range in_int8 {
		print(f14(x), " ")
	}
	println("int8 and -1")
	for _, x := range in_int8 {
		print(f15(x), " ")
	}
	println("int8 or -1")
	for _, x := range in_int8 {
		print(f16(x), " ")
	}
	println("int8 xor -1")
	for _, x := range in_int8 {
		a, b, c := f17(x)
		print(a, b, c, " ")
	}
	println("int8 cmp -1")
	for _, x := range in_int8 {
		print(f18(x), " ")
	}
	println("int8 add 0")
	for _, x := range in_int8 {
		print(f19(x), " ")
	}
	println("int8 sub 0")
	for _, x := range in_int8 {
		print(f20(x), " ")
	}
	println("int8 and 0")
	for _, x := range in_int8 {
		print(f21(x), " ")
	}
	println("int8 or 0")
	for _, x := range in_int8 {
		print(f22(x), " ")
	}
	println("int8 xor 0")
	for _, x := range in_int8 {
		a, b, c := f23(x)
		print(a, b, c, " ")
	}
	println("int8 cmp 0")
	for _, x := range in_int8 {
		print(f24(x), " ")
	}
	println("int8 add 1")
	for _, x := range in_int8 {
		print(f25(x), " ")
	}
	println("int8 sub 1")
	for _, x := range in_int8 {
		print(f26(x), " ")
	}
	println("int8 and 1")
	for _, x := range in_int8 {
		print(f27(x), " ")
	}
	println("int8 or 1")
	for _, x := range in_int8 {
		print(f28(x), " ")
	}
	println("int8 xor 1")
	for _, x := range in_int8 {
		a, b, c := f29(x)
		print(a, b, c, " ")
	}
	println("int8 cmp 1")
	for _, x := range in_int8 {
		print(f30(x), " ")
	}
	println("int8 add 2")
	for _, x := range in_int8 {
		print(f31(x), " ")
	}
	println("int8 sub 2")
	for _, x := range in_int8 {
		print(f32(x), " ")
	}
	println("int8 and 2")
	for _, x := range in_int8 {
		print(f33(x), " ")
	}
	println("int8 or 2")
	for _, x := range in_int8 {
		print(f34(x), " ")
	}
	println("int8 xor 2")
	for _, x := range in_int8 {
		a, b, c := f35(x)
		print(a, b, c, " ")
	}
	println("int8 cmp 2")
	for _, x := range in_int8 {
		print(f36(x), " ")
	}
	println("int8 add 126")
	for _, x := range in_int8 {
		print(f37(x), " ")
	}
	println("int8 sub 126")
	for _, x := range in_int8 {
		print(f38(x), " ")
	}
	println("int8 and 126")
	for _, x := range in_int8 {
		print(f39(x), " ")
	}
	println("int8 or 126")
	for _, x := range in_int8 {
		print(f40(x), " ")
	}
	println("int8 xor 126")
	for _, x := range in_int8 {
		a, b, c := f41(x)
		print(a, b, c, " ")
	}
	println("int8 cmp 126")
	for _, x := range in_int8 {
		print(f42(x), " ")
	}
	println("int8 add 127")
	for _, x := range in_int8 {
		print(f43(x), " ")
	}
	println("int8 sub 127")
	for _, x := range in_int8 {
		print(f44(x), " ")
	}
	println("int8 and 127")
	for _, x := range in_int8 {
		print(f45(x), " ")
	}
	println("int8 or 127")
	for _, x := range in_int8 {
		print(f46(x), " ")
	}
	println("int8 xor 127")
	for _, x := range in_int8 {
		a, b, c := f47(x)
		print(a, b, c, " ")
	}
	println("int8 cmp 127")
	for _, x := range in_int16 {
		print(f48(x), " ")
	}
	println("int16 add -32768")
	for _, x := range in_int16 {
		print(f49(x), " ")
	}
	println("int16 sub -32768")
	for _, x := range in_int16 {
		print(f50(x), " ")
	}
	println("int16 and -32768")
	for _, x := range in_int16 {
		print(f51(x), " ")
	}
	println("int16 or -32768")
	for _, x := range in_int16 {
		print(f52(x), " ")
	}
	println("int16 xor -32768")
	for _, x := range in_int16 {
		a, b, c := f53(x)
		print(a, b, c, " ")
	}
	println("int16 cmp -32768")
	for _, x := range in_int16 {
		print(f54(x), " ")
	}
	println("int16 add -32767")
	for _, x := range in_int16 {
		print(f55(x), " ")
	}
	println("int16 sub -32767")
	for _, x := range in_int16 {
		print(f56(x), " ")
	}
	println("int16 and -32767")
	for _, x := range in_int16 {
		print(f57(x), " ")
	}
	println("int16 or -32767")
	for _, x := range in_int16 {
		print(f58(x), " ")
	}
	println("int16 xor -32767")
	for _, x := range in_int16 {
		a, b, c := f59(x)
		print(a, b, c, " ")
	}
	println("int16 cmp -32767")
	for _, x := range in_int16 {
		print(f60(x), " ")
	}
	println("int16 add -1")
	for _, x := range in_int16 {
		print(f61(x), " ")
	}
	println("int16 sub -1")
	for _, x := range in_int16 {
		print(f62(x), " ")
	}
	println("int16 and -1")
	for _, x := range in_int16 {
		print(f63(x), " ")
	}
	println("int16 or -1")
	for _, x := range in_int16 {
		print(f64(x), " ")
	}
	println("int16 xor -1")
	for _, x := range in_int16 {
		a, b, c := f65(x)
		print(a, b, c, " ")
	}
	println("int16 cmp -1")
	for _, x := range in_int16 {
		print(f66(x), " ")
	}
	println("int16 add 0")
	for _, x := range in_int16 {
		print(f67(x), " ")
	}
	println("int16 sub 0")
	for _, x := range in_int16 {
		print(f68(x), " ")
	}
	println("int16 and 0")
	for _, x := range in_int16 {
		print(f69(x), " ")
	}
	println("int16 or 0")
	for _, x := range in_int16 {
		print(f70(x), " ")
	}
	println("int16 xor 0")
	for _, x := range in_int16 {
		a, b, c := f71(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 0")
	for _, x := range in_int16 {
		print(f72(x), " ")
	}
	println("int16 add 1")
	for _, x := range in_int16 {
		print(f73(x), " ")
	}
	println("int16 sub 1")
	for _, x := range in_int16 {
		print(f74(x), " ")
	}
	println("int16 and 1")
	for _, x := range in_int16 {
		print(f75(x), " ")
	}
	println("int16 or 1")
	for _, x := range in_int16 {
		print(f76(x), " ")
	}
	println("int16 xor 1")
	for _, x := range in_int16 {
		a, b, c := f77(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 1")
	for _, x := range in_int16 {
		print(f78(x), " ")
	}
	println("int16 add 2")
	for _, x := range in_int16 {
		print(f79(x), " ")
	}
	println("int16 sub 2")
	for _, x := range in_int16 {
		print(f80(x), " ")
	}
	println("int16 and 2")
	for _, x := range in_int16 {
		print(f81(x), " ")
	}
	println("int16 or 2")
	for _, x := range in_int16 {
		print(f82(x), " ")
	}
	println("int16 xor 2")
	for _, x := range in_int16 {
		a, b, c := f83(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 2")
	for _, x := range in_int16 {
		print(f84(x), " ")
	}
	println("int16 add 4095")
	for _, x := range in_int16 {
		print(f85(x), " ")
	}
	println("int16 sub 4095")
	for _, x := range in_int16 {
		print(f86(x), " ")
	}
	println("int16 and 4095")
	for _, x := range in_int16 {
		print(f87(x), " ")
	}
	println("int16 or 4095")
	for _, x := range in_int16 {
		print(f88(x), " ")
	}
	println("int16 xor 4095")
	for _, x := range in_int16 {
		a, b, c := f89(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 4095")
	for _, x := range in_int16 {
		print(f90(x), " ")
	}
	println("int16 add 4096")
	for _, x := range in_int16 {
		print(f91(x), " ")
	}
	println("int16 sub 4096")
	for _, x := range in_int16 {
		print(f92(x), " ")
	}
	println("int16 and 4096")
	for _, x := range in_int16 {
		print(f93(x), " ")
	}
	println("int16 or 4096")
	for _, x := range in_int16 {
		print(f94(x), " ")
	}
	println("int16 xor 4096")
	for _, x := range in_int16 {
		a, b, c := f95(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 4096")
	for _, x := range in_int16 {
		print(f96(x), " ")
	}
	println("int16 add 4097")
	for _, x := range in_int16 {
		print(f97(x), " ")
	}
	println("int16 sub 4097")
	for _, x := range in_int16 {
		print(f98(x), " ")
	}
	println("int16 and 4097")
	for _, x := range in_int16 {
		print(f99(x), " ")
	}
	println("int16 or 4097")
	for _, x := range in_int16 {
		print(f100(x), " ")
	}
	println("int16 xor 4097")
	for _, x := range in_int16 {
		a, b, c := f101(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 4097")
	for _, x := range in_int16 {
		print(f102(x), " ")
	}
	println("int16 add 32766")
	for _, x := range in_int16 {
		print(f103(x), " ")
	}
	println("int16 sub 32766")
	for _, x := range in_int16 {
		print(f104(x), " ")
	}
	println("int16 and 32766")
	for _, x := range in_int16 {
		print(f105(x), " ")
	}
	println("int16 or 32766")
	for _, x := range in_int16 {
		print(f106(x), " ")
	}
	println("int16 xor 32766")
	for _, x := range in_int16 {
		a, b, c := f107(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 32766")
	for _, x := range in_int16 {
		print(f108(x), " ")
	}
	println("int16 add 32767")
	for _, x := range in_int16 {
		print(f109(x), " ")
	}
	println("int16 sub 32767")
	for _, x := range in_int16 {
		print(f110(x), " ")
	}
	println("int16 and 32767")
	for _, x := range in_int16 {
		print(f111(x), " ")
	}
	println("int16 or 32767")
	for _, x := range in_int16 {
		print(f112(x), " ")
	}
	println("int16 xor 32767")
	for _, x := range in_int16 {
		a, b, c := f113(x)
		print(a, b, c, " ")
	}
	println("int16 cmp 32767")
	for _, x := range in_int16 {
		print(f114(x), " ")
	}
	println("int16 add -4096")
	for _, x := range in_int16 {
		print(f115(x), " ")
	}
	println("int16 sub -4096")
	for _, x := range in_int16 {
		print(f116(x), " ")
	}
	println("int16 and -4096")
	for _, x := range in_int16 {
		print(f117(x), " ")
	}
	println("int16 or -4096")
	for _, x := range in_int16 {
		print(f118(x), " ")
	}
	println("int16 xor -4096")
	for _, x := range in_int16 {
		a, b, c := f119(x)
		print(a, b, c, " ")
	}
	println("int16 cmp -4096")
	for _, x := range in_int16 {
		print(f120(x), " ")
	}
	println("int16 add -4095")
	for _, x := range in_int16 {
		print(f121(x), " ")
	}
	println("int16 sub -4095")
	for _, x := range in_int16 {
		print(f122(x), " ")
	}
	println("int16 and -4095")
	for _, x := range in_int16 {
		print(f123(x), " ")
	}
	println("int16 or -4095")
	for _, x := range in_int16 {
		print(f124(x), " ")
	}
	println("int16 xor -4095")
	for _, x := range in_int16 {
		a, b, c := f125(x)
		print(a, b, c, " ")
	}
	println("int16 cmp -4095")
	for _, x := range in_int32 {
		print(f126(x), " ")
	}
	println("int32 add -2147483648")
	for _, x := range in_int32 {
		print(f127(x), " ")
	}
	println("int32 sub -2147483648")
	for _, x := range in_int32 {
		print(f128(x), " ")
	}
	println("int32 and -2147483648")
	for _, x := range in_int32 {
		print(f129(x), " ")
	}
	println("int32 or -2147483648")
	for _, x := range in_int32 {
		print(f130(x), " ")
	}
	println("int32 xor -2147483648")
	for _, x := range in_int32 {
		a, b, c := f131(x)
		print(a, b, c, " ")
	}
	println("int32 cmp -2147483648")
	for _, x := range in_int32 {
		print(f132(x), " ")
	}
	println("int32 add -2147483647")
	for _, x := range in_int32 {
		print(f133(x), " ")
	}
	println("int32 sub -2147483647")
	for _, x := range in_int32 {
		print(f134(x), " ")
	}
	println("int32 and -2147483647")
	for _, x := range in_int32 {
		print(f135(x), " ")
	}
	println("int32 or -2147483647")
	for _, x := range in_int32 {
		print(f136(x), " ")
	}
	println("int32 xor -2147483647")
	for _, x := range in_int32 {
		a, b, c := f137(x)
		print(a, b, c, " ")
	}
	println("int32 cmp -2147483647")
	for _, x := range in_int32 {
		print(f138(x), " ")
	}
	println("int32 add -1")
	for _, x := range in_int32 {
		print(f139(x), " ")
	}
	println("int32 sub -1")
	for _, x := range in_int32 {
		print(f140(x), " ")
	}
	println("int32 and -1")
	for _, x := range in_int32 {
		print(f141(x), " ")
	}
	println("int32 or -1")
	for _, x := range in_int32 {
		print(f142(x), " ")
	}
	println("int32 xor -1")
	for _, x := range in_int32 {
		a, b, c := f143(x)
		print(a, b, c, " ")
	}
	println("int32 cmp -1")
	for _, x := range in_int32 {
		print(f144(x), " ")
	}
	println("int32 add 0")
	for _, x := range in_int32 {
		print(f145(x), " ")
	}
	println("int32 sub 0")
	for _, x := range in_int32 {
		print(f146(x), " ")
	}
	println("int32 and 0")
	for _, x := range in_int32 {
		print(f147(x), " ")
	}
	println("int32 or 0")
	for _, x := range in_int32 {
		print(f148(x), " ")
	}
	println("int32 xor 0")
	for _, x := range in_int32 {
		a, b, c := f149(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 0")
	for _, x := range in_int32 {
		print(f150(x), " ")
	}
	println("int32 add 1")
	for _, x := range in_int32 {
		print(f151(x), " ")
	}
	println("int32 sub 1")
	for _, x := range in_int32 {
		print(f152(x), " ")
	}
	println("int32 and 1")
	for _, x := range in_int32 {
		print(f153(x), " ")
	}
	println("int32 or 1")
	for _, x := range in_int32 {
		print(f154(x), " ")
	}
	println("int32 xor 1")
	for _, x := range in_int32 {
		a, b, c := f155(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 1")
	for _, x := range in_int32 {
		print(f156(x), " ")
	}
	println("int32 add 2")
	for _, x := range in_int32 {
		print(f157(x), " ")
	}
	println("int32 sub 2")
	for _, x := range in_int32 {
		print(f158(x), " ")
	}
	println("int32 and 2")
	for _, x := range in_int32 {
		print(f159(x), " ")
	}
	println("int32 or 2")
	for _, x := range in_int32 {
		print(f160(x), " ")
	}
	println("int32 xor 2")
	for _, x := range in_int32 {
		a, b, c := f161(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 2")
	for _, x := range in_int32 {
		print(f162(x), " ")
	}
	println("int32 add 4095")
	for _, x := range in_int32 {
		print(f163(x), " ")
	}
	println("int32 sub 4095")
	for _, x := range in_int32 {
		print(f164(x), " ")
	}
	println("int32 and 4095")
	for _, x := range in_int32 {
		print(f165(x), " ")
	}
	println("int32 or 4095")
	for _, x := range in_int32 {
		print(f166(x), " ")
	}
	println("int32 xor 4095")
	for _, x := range in_int32 {
		a, b, c := f167(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 4095")
	for _, x := range in_int32 {
		print(f168(x), " ")
	}
	println("int32 add 4096")
	for _, x := range in_int32 {
		print(f169(x), " ")
	}
	println("int32 sub 4096")
	for _, x := range in_int32 {
		print(f170(x), " ")
	}
	println("int32 and 4096")
	for _, x := range in_int32 {
		print(f171(x), " ")
	}
	println("int32 or 4096")
	for _, x := range in_int32 {
		print(f172(x), " ")
	}
	println("int32 xor 4096")
	for _, x := range in_int32 {
		a, b, c := f173(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 4096")
	for _, x := range in_int32 {
		print(f174(x), " ")
	}
	println("int32 add 4097")
	for _, x := range in_int32 {
		print(f175(x), " ")
	}
	println("int32 sub 4097")
	for _, x := range in_int32 {
		print(f176(x), " ")
	}
	println("int32 and 4097")
	for _, x := range in_int32 {
		print(f177(x), " ")
	}
	println("int32 or 4097")
	for _, x := range in_int32 {
		print(f178(x), " ")
	}
	println("int32 xor 4097")
	for _, x := range in_int32 {
		a, b, c := f179(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 4097")
	for _, x := range in_int32 {
		print(f180(x), " ")
	}
	println("int32 add 16773120")
	for _, x := range in_int32 {
		print(f181(x), " ")
	}
	println("int32 sub 16773120")
	for _, x := range in_int32 {
		print(f182(x), " ")
	}
	println("int32 and 16773120")
	for _, x := range in_int32 {
		print(f183(x), " ")
	}
	println("int32 or 16773120")
	for _, x := range in_int32 {
		print(f184(x), " ")
	}
	println("int32 xor 16773120")
	for _, x := range in_int32 {
		a, b, c := f185(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 16773120")
	for _, x := range in_int32 {
		print(f186(x), " ")
	}
	println("int32 add 16777216")
	for _, x := range in_int32 {
		print(f187(x), " ")
	}
	println("int32 sub 16777216")
	for _, x := range in_int32 {
		print(f188(x), " ")
	}
	println("int32 and 16777216")
	for _, x := range in_int32 {
		print(f189(x), " ")
	}
	println("int32 or 16777216")
	for _, x := range in_int32 {
		print(f190(x), " ")
	}
	println("int32 xor 16777216")
	for _, x := range in_int32 {
		a, b, c := f191(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 16777216")
	for _, x := range in_int32 {
		print(f192(x), " ")
	}
	println("int32 add 2147483646")
	for _, x := range in_int32 {
		print(f193(x), " ")
	}
	println("int32 sub 2147483646")
	for _, x := range in_int32 {
		print(f194(x), " ")
	}
	println("int32 and 2147483646")
	for _, x := range in_int32 {
		print(f195(x), " ")
	}
	println("int32 or 2147483646")
	for _, x := range in_int32 {
		print(f196(x), " ")
	}
	println("int32 xor 2147483646")
	for _, x := range in_int32 {
		a, b, c := f197(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 2147483646")
	for _, x := range in_int32 {
		print(f198(x), " ")
	}
	println("int32 add 2147483647")
	for _, x := range in_int32 {
		print(f199(x), " ")
	}
	println("int32 sub 2147483647")
	for _, x := range in_int32 {
		print(f200(x), " ")
	}
	println("int32 and 2147483647")
	for _, x := range in_int32 {
		print(f201(x), " ")
	}
	println("int32 or 2147483647")
	for _, x := range in_int32 {
		print(f202(x), " ")
	}
	println("int32 xor 2147483647")
	for _, x := range in_int32 {
		a, b, c := f203(x)
		print(a, b, c, " ")
	}
	println("int32 cmp 2147483647")
	for _, x := range in_int32 {
		print(f204(x), " ")
	}
	println("int32 add -4096")
	for _, x := range in_int32 {
		print(f205(x), " ")
	}
	println("int32 sub -4096")
	for _, x := range in_int32 {
		print(f206(x), " ")
	}
	println("int32 and -4096")
	for _, x := range in_int32 {
		print(f207(x), " ")
	}
	println("int32 or -4096")
	for _, x := range in_int32 {
		print(f208(x), " ")
	}
	println("int32 xor -4096")
	for _, x := range in_int32 {
		a, b, c := f209(x)
		print(a, b, c, " ")
	}
	println("int32 cmp -4096")
	for _, x := range in_int32 {
		print(f210(x), " ")
	}
	println("int32 add -4095")
	for _, x := range in_int32 {
		print(f211(x), " ")
	}
	println("int32 sub -4095")
	for _, x := range in_int32 {
		print(f212(x), " ")
	}
	println("int32 and -4095")
	for _, x := range in_int32 {
		print(f213(x), " ")
	}
	println("int32 or -4095")
	for _, x := range in_int32 {
		print(f214(x), " ")
	}
	println("int32 xor -4095")
	for _, x := range in_int32 {
		a, b, c := f215(x)
		print(a, b, c, " ")
	}
	println("int32 cmp -4095")
	for _, x := range in_int64 {
		print(f216(x), " ")
	}
	println("int64 add -9223372036854775808")
	for _, x := range in_int64 {
		print(f217(x), " ")
	}
	println("int64 sub -9223372036854775808")
	for _, x := range in_int64 {
		print(f218(x), " ")
	}
	println("int64 and -9223372036854775808")
	for _, x := range in_int64 {
		print(f219(x), " ")
	}
	println("int64 or -9223372036854775808")
	for _, x := range in_int64 {
		print(f220(x), " ")
	}
	println("int64 xor -9223372036854775808")
	for _, x := range in_int64 {
		a, b, c := f221(x)
		print(a, b, c, " ")
	}
	println("int64 cmp -9223372036854775808")
	for _, x := range in_int64 {
		print(f222(x), " ")
	}
	println("int64 add -9223372036854775807")
	for _, x := range in_int64 {
		print(f223(x), " ")
	}
	println("int64 sub -9223372036854775807")
	for _, x := range in_int64 {
		print(f224(x), " ")
	}
	println("int64 and -9223372036854775807")
	for _, x := range in_int64 {
		print(f225(x), " ")
	}
	println("int64 or -9223372036854775807")
	for _, x := range in_int64 {
		print(f226(x), " ")
	}
	println("int64 xor -9223372036854775807")
	for _, x := range in_int64 {
		a, b, c := f227(x)
		print(a, b, c, " ")
	}
	println("int64 cmp -9223372036854775807")
	for _, x := range in_int64 {
		print(f228(x), " ")
	}
	println("int64 add -1")
	for _, x := range in_int64 {
		print(f229(x), " ")
	}
	println("int64 sub -1")
	for _, x := range in_int64 {
		print(f230(x), " ")
	}
	println("int64 and -1")
	for _, x := range in_int64 {
		print(f231(x), " ")
	}
	println("int64 or -1")
	for _, x := range in_int64 {
		print(f232(x), " ")
	}
	println("int64 xor -1")
	for _, x := range in_int64 {
		a, b, c := f233(x)
		print(a, b, c, " ")
	}
	println("int64 cmp -1")
	for _, x := range in_int64 {
		print(f234(x), " ")
	}
	println("int64 add 0")
	for _, x := range in_int64 {
		print(f235(x), " ")
	}
	println("int64 sub 0")
	for _, x := range in_int64 {
		print(f236(x), " ")
	}
	println("int64 and 0")
	for _, x := range in_int64 {
		print(f237(x), " ")
	}
	println("int64 or 0")
	for _, x := range in_int64 {
		print(f238(x), " ")
	}
	println("int64 xor 0")
	for _, x := range in_int64 {
		a, b, c := f239(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 0")
	for _, x := range in_int64 {
		print(f240(x), " ")
	}
	println("int64 add 1")
	for _, x := range in_int64 {
		print(f241(x), " ")
	}
	println("int64 sub 1")
	for _, x := range in_int64 {
		print(f242(x), " ")
	}
	println("int64 and 1")
	for _, x := range in_int64 {
		print(f243(x), " ")
	}
	println("int64 or 1")
	for _, x := range in_int64 {
		print(f244(x), " ")
	}
	println("int64 xor 1")
	for _, x := range in_int64 {
		a, b, c := f245(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 1")
	for _, x := range in_int64 {
		print(f246(x), " ")
	}
	println("int64 add 2")
	for _, x := range in_int64 {
		print(f247(x), " ")
	}
	println("int64 sub 2")
	for _, x := range in_int64 {
		print(f248(x), " ")
	}
	println("int64 and 2")
	for _, x := range in_int64 {
		print(f249(x), " ")
	}
	println("int64 or 2")
	for _, x := range in_int64 {
		print(f250(x), " ")
	}
	println("int64 xor 2")
	for _, x := range in_int64 {
		a, b, c := f251(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 2")
	for _, x := range in_int64 {
		print(f252(x), " ")
	}
	println("int64 add 4095")
	for _, x := range in_int64 {
		print(f253(x), " ")
	}
	println("int64 sub 4095")
	for _, x := range in_int64 {
		print(f254(x), " ")
	}
	println("int64 and 4095")
	for _, x := range in_int64 {
		print(f255(x), " ")
	}
	println("int64 or 4095")
	for _, x := range in_int64 {
		print(f256(x), " ")
	}
	println("int64 xor 4095")
	for _, x := range in_int64 {
		a, b, c := f257(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 4095")
	for _, x := range in_int64 {
		print(f258(x), " ")
	}
	println("int64 add 4096")
	for _, x := range in_int64 {
		print(f259(x), " ")
	}
	println("int64 sub 4096")
	for _, x := range in_int64 {
		print(f260(x), " ")
	}
	println("int64 and 4096")
	for _, x := range in_int64 {
		print(f261(x), " ")
	}
	println("int64 or 4096")
	for _, x := range in_int64 {
		print(f262(x), " ")
	}
	println("int64 xor 4096")
	for _, x := range in_int64 {
		a, b, c := f263(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 4096")
	for _, x := range in_int64 {
		print(f264(x), " ")
	}
	println("int64 add 4097")
	for _, x := range in_int64 {
		print(f265(x), " ")
	}
	println("int64 sub 4097")
	for _, x := range in_int64 {
		print(f266(x), " ")
	}
	println("int64 and 4097")
	for _, x := range in_int64 {
		print(f267(x), " ")
	}
	println("int64 or 4097")
	for _, x := range in_int64 {
		print(f268(x), " ")
	}
	println("int64 xor 4097")
	for _, x := range in_int64 {
		a, b, c := f269(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 4097")
	for _, x := range in_int64 {
		print(f270(x), " ")
	}
	println("int64 add 16773120")
	for _, x := range in_int64 {
		print(f271(x), " ")
	}
	println("int64 sub 16773120")
	for _, x := range in_int64 {
		print(f272(x), " ")
	}
	println("int64 and 16773120")
	for _, x := range in_int64 {
		print(f273(x), " ")
	}
	println("int64 or 16773120")
	for _, x := range in_int64 {
		print(f274(x), " ")
	}
	println("int64 xor 16773120")
	for _, x := range in_int64 {
		a, b, c := f275(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 16773120")
	for _, x := range in_int64 {
		print(f276(x), " ")
	}
	println("int64 add 16777216")
	for _, x := range in_int64 {
		print(f277(x), " ")
	}
	println("int64 sub 16777216")
	for _, x := range in_int64 {
		print(f278(x), " ")
	}
	println("int64 and 16777216")
	for _, x := range in_int64 {
		print(f279(x), " ")
	}
	println("int64 or 16777216")
	for _, x := range in_int64 {
		print(f280(x), " ")
	}
	println("int64 xor 16777216")
	for _, x := range in_int64 {
		a, b, c := f281(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 16777216")
	for _, x := range in_int64 {
		print(f282(x), " ")
	}
	println("int64 add 9223372036854775806")
	for _, x := range in_int64 {
		print(f283(x), " ")
	}
	println("int64 sub 9223372036854775806")
	for _, x := range in_int64 {
		print(f284(x), " ")
	}
	println("int64 and 9223372036854775806")
	for _, x := range in_int64 {
		print(f285(x), " ")
	}
	println("int64 or 9223372036854775806")
	for _, x := range in_int64 {
		print(f286(x), " ")
	}
	println("int64 xor 9223372036854775806")
	for _, x := range in_int64 {
		a, b, c := f287(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 9223372036854775806")
	for _, x := range in_int64 {
		print(f288(x), " ")
	}
	println("int64 add 9223372036854775807")
	for _, x := range in_int64 {
		print(f289(x), " ")
	}
	println("int64 sub 9223372036854775807")
	for _, x := range in_int64 {
		print(f290(x), " ")
	}
	println("int64 and 9223372036854775807")
	for _, x := range in_int64 {
		print(f291(x), " ")
	}
	println("int64 or 9223372036854775807")
	for _, x := range in_int64 {
		print(f292(x), " ")
	}
	println("int64 xor 9223372036854775807")
	for _, x := range in_int64 {
		a, b, c := f293(x)
		print(a, b, c, " ")
	}
	println("int64 cmp 9223372036854775807")
	for _, x := range in_int64 {
		print(f294(x), " ")
	}
	println("int64 add -4096")
	for _, x := range in_int64 {
		print(f295(x), " ")
	}
	println("int64 sub -4096")
	for _, x := range in_int64 {
		print(f296(x), " ")
	}
	println("int64 and -4096")
	for _, x := range in_int64 {
		print(f297(x), " ")
	}
	println("int64 or -4096")
	for _, x := range in_int64 {
		print(f298(x), " ")
	}
	println("int64 xor -4096")
	for _, x := range in_int64 {
		a, b, c := f299(x)
		print(a, b, c, " ")
	}
	println("int64 cmp -4096")
	for _, x := range in_int64 {
		print(f300(x), " ")
	}
	println("int64 add -4095")
	for _, x := range in_int64 {
		print(f301(x), " ")
	}
	println("int64 sub -4095")
	for _, x := range in_int64 {
		print(f302(x), " ")
	}
	println("int64 and -4095")
	for _, x := range in_int64 {
		print(f303(x), " ")
	}
	println("int64 or -4095")
	for _, x := range in_int64 {
		print(f304(x), " ")
	}
	println("int64 xor -4095")
	for _, x := range in_int64 {
		a, b, c := f305(x)
		print(a, b, c, " ")
	}
	println("int64 cmp -4095")
	for _, x := range in_uint8 {
		print(f306(x), " ")
	}
	println("uint8 add 0")
	for _, x := range in_uint8 {
		print(f307(x), " ")
	}
	println("uint8 sub 0")
	for _, x := range in_uint8 {
		print(f308(x), " ")
	}
	println("uint8 and 0")
	for _, x := range in_uint8 {
		print(f309(x), " ")
	}
	println("uint8 or 0")
	for _, x := range in_uint8 {
		print(f310(x), " ")
	}
	println("uint8 xor 0")
	for _, x := range in_uint8 {
		a, b, c := f311(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 0")
	for _, x := range in_uint8 {
		print(f312(x), " ")
	}
	println("uint8 add 1")
	for _, x := range in_uint8 {
		print(f313(x), " ")
	}
	println("uint8 sub 1")
	for _, x := range in_uint8 {
		print(f314(x), " ")
	}
	println("uint8 and 1")
	for _, x := range in_uint8 {
		print(f315(x), " ")
	}
	println("uint8 or 1")
	for _, x := range in_uint8 {
		print(f316(x), " ")
	}
	println("uint8 xor 1")
	for _, x := range in_uint8 {
		a, b, c := f317(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 1")
	for _, x := range in_uint8 {
		print(f318(x), " ")
	}
	println("uint8 add 2")
	for _, x := range in_uint8 {
		print(f319(x), " ")
	}
	println("uint8 sub 2")
	for _, x := range in_uint8 {
		print(f320(x), " ")
	}
	println("uint8 and 2")
	for _, x := range in_uint8 {
		print(f321(x), " ")
	}
	println("uint8 or 2")
	for _, x := range in_uint8 {
		print(f322(x), " ")
	}
	println("uint8 xor 2")
	for _, x := range in_uint8 {
		a, b, c := f323(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 2")
	for _, x := range in_uint8 {
		print(f324(x), " ")
	}
	println("uint8 add 254")
	for _, x := range in_uint8 {
		print(f325(x), " ")
	}
	println("uint8 sub 254")
	for _, x := range in_uint8 {
		print(f326(x), " ")
	}
	println("uint8 and 254")
	for _, x := range in_uint8 {
		print(f327(x), " ")
	}
	println("uint8 or 254")
	for _, x := range in_uint8 {
		print(f328(x), " ")
	}
	println("uint8 xor 254")
	for _, x := range in_uint8 {
		a, b, c := f329(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 254")
	for _, x := range in_uint8 {
		print(f330(x), " ")
	}
	println("uint8 add 255")
	for _, x := range in_uint8 {
		print(f331(x), " ")
	}
	println("uint8 sub 255")
	for _, x := range in_uint8 {
		print(f332(x), " ")
	}
	println("uint8 and 255")
	for _, x := range in_uint8 {
		print(f333(x), " ")
	}
	println("uint8 or 255")
	for _, x := range in_uint8 {
		print(f334(x), " ")
	}
	println("uint8 xor 255")
	for _, x := range in_uint8 {
		a, b, c := f335(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 255")
	for _, x := range in_uint8 {
		print(f336(x), " ")
	}
	println("uint8 add 128")
	for _, x := range in_uint8 {
		print(f337(x), " ")
	}
	println("uint8 sub 128")
	for _, x := range in_uint8 {
		print(f338(x), " ")
	}
	println("uint8 and 128")
	for _, x := range in_uint8 {
		print(f339(x), " ")
	}
	println("uint8 or 128")
	for _, x := range in_uint8 {
		print(f340(x), " ")
	}
	println("uint8 xor 128")
	for _, x := range in_uint8 {
		a, b, c := f341(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 128")
	for _, x := range in_uint8 {
		print(f342(x), " ")
	}
	println("uint8 add 127")
	for _, x := range in_uint8 {
		print(f343(x), " ")
	}
	println("uint8 sub 127")
	for _, x := range in_uint8 {
		print(f344(x), " ")
	}
	println("uint8 and 127")
	for _, x := range in_uint8 {
		print(f345(x), " ")
	}
	println("uint8 or 127")
	for _, x := range in_uint8 {
		print(f346(x), " ")
	}
	println("uint8 xor 127")
	for _, x := range in_uint8 {
		a, b, c := f347(x)
		print(a, b, c, " ")
	}
	println("uint8 cmp 127")
	for _, x := range in_uint16 {
		print(f348(x), " ")
	}
	println("uint16 add 0")
	for _, x := range in_uint16 {
		print(f349(x), " ")
	}
	println("uint16 sub 0")
	for _, x := range in_uint16 {
		print(f350(x), " ")
	}
	println("uint16 and 0")
	for _, x := range in_uint16 {
		print(f351(x), " ")
	}
	println("uint16 or 0")
	for _, x := range in_uint16 {
		print(f352(x), " ")
	}
	println("uint16 xor 0")
	for _, x := range in_uint16 {
		a, b, c := f353(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 0")
	for _, x := range in_uint16 {
		print(f354(x), " ")
	}
	println("uint16 add 1")
	for _, x := range in_uint16 {
		print(f355(x), " ")
	}
	println("uint16 sub 1")
	for _, x := range in_uint16 {
		print(f356(x), " ")
	}
	println("uint16 and 1")
	for _, x := range in_uint16 {
		print(f357(x), " ")
	}
	println("uint16 or 1")
	for _, x := range in_uint16 {
		print(f358(x), " ")
	}
	println("uint16 xor 1")
	for _, x := range in_uint16 {
		a, b, c := f359(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 1")
	for _, x := range in_uint16 {
		print(f360(x), " ")
	}
	println("uint16 add 2")
	for _, x := range in_uint16 {
		print(f361(x), " ")
	}
	println("uint16 sub 2")
	for _, x := range in_uint16 {
		print(f362(x), " ")
	}
	println("uint16 and 2")
	for _, x := range in_uint16 {
		print(f363(x), " ")
	}
	println("uint16 or 2")
	for _, x := range in_uint16 {
		print(f364(x), " ")
	}
	println("uint16 xor 2")
	for _, x := range in_uint16 {
		a, b, c := f365(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 2")
	for _, x := range in_uint16 {
		print(f366(x), " ")
	}
	println("uint16 add 4095")
	for _, x := range in_uint16 {
		print(f367(x), " ")
	}
	println("uint16 sub 4095")
	for _, x := range in_uint16 {
		print(f368(x), " ")
	}
	println("uint16 and 4095")
	for _, x := range in_uint16 {
		print(f369(x), " ")
	}
	println("uint16 or 4095")
	for _, x := range in_uint16 {
		print(f370(x), " ")
	}
	println("uint16 xor 4095")
	for _, x := range in_uint16 {
		a, b, c := f371(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 4095")
	for _, x := range in_uint16 {
		print(f372(x), " ")
	}
	println("uint16 add 4096")
	for _, x := range in_uint16 {
		print(f373(x), " ")
	}
	println("uint16 sub 4096")
	for _, x := range in_uint16 {
		print(f374(x), " ")
	}
	println("uint16 and 4096")
	for _, x := range in_uint16 {
		print(f375(x), " ")
	}
	println("uint16 or 4096")
	for _, x := range in_uint16 {
		print(f376(x), " ")
	}
	println("uint16 xor 4096")
	for _, x := range in_uint16 {
		a, b, c := f377(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 4096")
	for _, x := range in_uint16 {
		print(f378(x), " ")
	}
	println("uint16 add 4097")
	for _, x := range in_uint16 {
		print(f379(x), " ")
	}
	println("uint16 sub 4097")
	for _, x := range in_uint16 {
		print(f380(x), " ")
	}
	println("uint16 and 4097")
	for _, x := range in_uint16 {
		print(f381(x), " ")
	}
	println("uint16 or 4097")
	for _, x := range in_uint16 {
		print(f382(x), " ")
	}
	println("uint16 xor 4097")
	for _, x := range in_uint16 {
		a, b, c := f383(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 4097")
	for _, x := range in_uint16 {
		print(f384(x), " ")
	}
	println("uint16 add 65534")
	for _, x := range in_uint16 {
		print(f385(x), " ")
	}
	println("uint16 sub 65534")
	for _, x := range in_uint16 {
		print(f386(x), " ")
	}
	println("uint16 and 65534")
	for _, x := range in_uint16 {
		print(f387(x), " ")
	}
	println("uint16 or 65534")
	for _, x := range in_uint16 {
		print(f388(x), " ")
	}
	println("uint16 xor 65534")
	for _, x := range in_uint16 {
		a, b, c := f389(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 65534")
	for _, x := range in_uint16 {
		print(f390(x), " ")
	}
	println("uint16 add 65535")
	for _, x := range in_uint16 {
		print(f391(x), " ")
	}
	println("uint16 sub 65535")
	for _, x := range in_uint16 {
		print(f392(x), " ")
	}
	println("uint16 and 65535")
	for _, x := range in_uint16 {
		print(f393(x), " ")
	}
	println("uint16 or 65535")
	for _, x := range in_uint16 {
		print(f394(x), " ")
	}
	println("uint16 xor 65535")
	for _, x := range in_uint16 {
		a, b, c := f395(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 65535")
	for _, x := range in_uint16 {
		print(f396(x), " ")
	}
	println("uint16 add 32768")
	for _, x := range in_uint16 {
		print(f397(x), " ")
	}
	println("uint16 sub 32768")
	for _, x := range in_uint16 {
		print(f398(x), " ")
	}
	println("uint16 and 32768")
	for _, x := range in_uint16 {
		print(f399(x), " ")
	}
	println("uint16 or 32768")
	for _, x := range in_uint16 {
		print(f400(x), " ")
	}
	println("uint16 xor 32768")
	for _, x := range in_uint16 {
		a, b, c := f401(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 32768")
	for _, x := range in_uint16 {
		print(f402(x), " ")
	}
	println("uint16 add 32767")
	for _, x := range in_uint16 {
		print(f403(x), " ")
	}
	println("uint16 sub 32767")
	for _, x := range in_uint16 {
		print(f404(x), " ")
	}
	println("uint16 and 32767")
	for _, x := range in_uint16 {
		print(f405(x), " ")
	}
	println("uint16 or 32767")
	for _, x := range in_uint16 {
		print(f406(x), " ")
	}
	println("uint16 xor 32767")
	for _, x := range in_uint16 {
		a, b, c := f407(x)
		print(a, b, c, " ")
	}
	println("uint16 cmp 32767")
	for _, x := range in_uint32 {
		print(f408(x), " ")
	}
	println("uint32 add 0")
	for _, x := range in_uint32 {
		print(f409(x), " ")
	}
	println("uint32 sub 0")
	for _, x := range in_uint32 {
		print(f410(x), " ")
	}
	println("uint32 and 0")
	for _, x := range in_uint32 {
		print(f411(x), " ")
	}
	println("uint32 or 0")
	for _, x := range in_uint32 {
		print(f412(x), " ")
	}
	println("uint32 xor 0")
	for _, x := range in_uint32 {
		a, b, c := f413(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 0")
	for _, x := range in_uint32 {
		print(f414(x), " ")
	}
	println("uint32 add 1")
	for _, x := range in_uint32 {
		print(f415(x), " ")
	}
	println("uint32 sub 1")
	for _, x := range in_uint32 {
		print(f416(x), " ")
	}
	println("uint32 and 1")
	for _, x := range in_uint32 {
		print(f417(x), " ")
	}
	println("uint32 or 1")
	for _, x := range in_uint32 {
		print(f418(x), " ")
	}
	println("uint32 xor 1")
	for _, x := range in_uint32 {
		a, b, c := f419(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 1")
	for _, x := range in_uint32 {
		print(f420(x), " ")
	}
	println("uint32 add 2")
	for _, x := range in_uint32 {
		print(f421(x), " ")
	}
	println("uint32 sub 2")
	for _, x := range in_uint32 {
		print(f422(x), " ")
	}
	println("uint32 and 2")
	for _, x := range in_uint32 {
		print(f423(x), " ")
	}
	println("uint32 or 2")
	for _, x := range in_uint32 {
		print(f424(x), " ")
	}
	println("uint32 xor 2")
	for _, x := range in_uint32 {
		a, b, c := f425(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 2")
	for _, x := range in_uint32 {
		print(f426(x), " ")
	}
	println("uint32 add 4095")
	for _, x := range in_uint32 {
		print(f427(x), " ")
	}
	println("uint32 sub 4095")
	for _, x := range in_uint32 {
		print(f428(x), " ")
	}
	println("uint32 and 4095")
	for _, x := range in_uint32 {
		print(f429(x), " ")
	}
	println("uint32 or 4095")
	for _, x := range in_uint32 {
		print(f430(x), " ")
	}
	println("uint32 xor 4095")
	for _, x := range in_uint32 {
		a, b, c := f431(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 4095")
	for _, x := range in_uint32 {
		print(f432(x), " ")
	}
	println("uint32 add 4096")
	for _, x := range in_uint32 {
		print(f433(x), " ")
	}
	println("uint32 sub 4096")
	for _, x := range in_uint32 {
		print(f434(x), " ")
	}
	println("uint32 and 4096")
	for _, x := range in_uint32 {
		print(f435(x), " ")
	}
	println("uint32 or 4096")
	for _, x := range in_uint32 {
		print(f436(x), " ")
	}
	println("uint32 xor 4096")
	for _, x := range in_uint32 {
		a, b, c := f437(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 4096")
	for _, x := range in_uint32 {
		print(f438(x), " ")
	}
	println("uint32 add 4097")
	for _, x := range in_uint32 {
		print(f439(x), " ")
	}
	println("uint32 sub 4097")
	for _, x := range in_uint32 {
		print(f440(x), " ")
	}
	println("uint32 and 4097")
	for _, x := range in_uint32 {
		print(f441(x), " ")
	}
	println("uint32 or 4097")
	for _, x := range in_uint32 {
		print(f442(x), " ")
	}
	println("uint32 xor 4097")
	for _, x := range in_uint32 {
		a, b, c := f443(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 4097")
	for _, x := range in_uint32 {
		print(f444(x), " ")
	}
	println("uint32 add 16773120")
	for _, x := range in_uint32 {
		print(f445(x), " ")
	}
	println("uint32 sub 16773120")
	for _, x := range in_uint32 {
		print(f446(x), " ")
	}
	println("uint32 and 16773120")
	for _, x := range in_uint32 {
		print(f447(x), " ")
	}
	println("uint32 or 16773120")
	for _, x := range in_uint32 {
		print(f448(x), " ")
	}
	println("uint32 xor 16773120")
	for _, x := range in_uint32 {
		a, b, c := f449(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 16773120")
	for _, x := range in_uint32 {
		print(f450(x), " ")
	}
	println("uint32 add 16777216")
	for _, x := range in_uint32 {
		print(f451(x), " ")
	}
	println("uint32 sub 16777216")
	for _, x := range in_uint32 {
		print(f452(x), " ")
	}
	println("uint32 and 16777216")
	for _, x := range in_uint32 {
		print(f453(x), " ")
	}
	println("uint32 or 16777216")
	for _, x := range in_uint32 {
		print(f454(x), " ")
	}
	println("uint32 xor 16777216")
	for _, x := range in_uint32 {
		a, b, c := f455(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 16777216")
	for _, x := range in_uint32 {
		print(f456(x), " ")
	}
	println("uint32 add 4294967294")
	for _, x := range in_uint32 {
		print(f457(x), " ")
	}
	println("uint32 sub 4294967294")
	for _, x := range in_uint32 {
		print(f458(x), " ")
	}
	println("uint32 and 4294967294")
	for _, x := range in_uint32 {
		print(f459(x), " ")
	}
	println("uint32 or 4294967294")
	for _, x := range in_uint32 {
		print(f460(x), " ")
	}
	println("uint32 xor 4294967294")
	for _, x := range in_uint32 {
		a, b, c := f461(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 4294967294")
	for _, x := range in_uint32 {
		print(f462(x), " ")
	}
	println("uint32 add 4294967295")
	for _, x := range in_uint32 {
		print(f463(x), " ")
	}
	println("uint32 sub 4294967295")
	for _, x := range in_uint32 {
		print(f464(x), " ")
	}
	println("uint32 and 4294967295")
	for _, x := range in_uint32 {
		print(f465(x), " ")
	}
	println("uint32 or 4294967295")
	for _, x := range in_uint32 {
		print(f466(x), " ")
	}
	println("uint32 xor 4294967295")
	for _, x := range in_uint32 {
		a, b, c := f467(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 4294967295")
	for _, x := range in_uint32 {
		print(f468(x), " ")
	}
	println("uint32 add 2147483648")
	for _, x := range in_uint32 {
		print(f469(x), " ")
	}
	println("uint32 sub 2147483648")
	for _, x := range in_uint32 {
		print(f470(x), " ")
	}
	println("uint32 and 2147483648")
	for _, x := range in_uint32 {
		print(f471(x), " ")
	}
	println("uint32 or 2147483648")
	for _, x := range in_uint32 {
		print(f472(x), " ")
	}
	println("uint32 xor 2147483648")
	for _, x := range in_uint32 {
		a, b, c := f473(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 2147483648")
	for _, x := range in_uint32 {
		print(f474(x), " ")
	}
	println("uint32 add 2147483647")
	for _, x := range in_uint32 {
		print(f475(x), " ")
	}
	println("uint32 sub 2147483647")
	for _, x := range in_uint32 {
		print(f476(x), " ")
	}
	println("uint32 and 2147483647")
	for _, x := range in_uint32 {
		print(f477(x), " ")
	}
	println("uint32 or 2147483647")
	for _, x := range in_uint32 {
		print(f478(x), " ")
	}
	println("uint32 xor 2147483647")
	for _, x := range in_uint32 {
		a, b, c := f479(x)
		print(a, b, c, " ")
	}
	println("uint32 cmp 2147483647")
	for _, x := range in_uint64 {
		print(f480(x), " ")
	}
	println("uint64 add 0")
	for _, x := range in_uint64 {
		print(f481(x), " ")
	}
	println("uint64 sub 0")
	for _, x := range in_uint64 {
		print(f482(x), " ")
	}
	println("uint64 and 0")
	for _, x := range in_uint64 {
		print(f483(x), " ")
	}
	println("uint64 or 0")
	for _, x := range in_uint64 {
		print(f484(x), " ")
	}
	println("uint64 xor 0")
	for _, x := range in_uint64 {
		a, b, c := f485(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 0")
	for _, x := range in_uint64 {
		print(f486(x), " ")
	}
	println("uint64 add 1")
	for _, x := range in_uint64 {
		print(f487(x), " ")
	}
	println("uint64 sub 1")
	for _, x := range in_uint64 {
		print(f488(x), " ")
	}
	println("uint64 and 1")
	for _, x := range in_uint64 {
		print(f489(x), " ")
	}
	println("uint64 or 1")
	for _, x := range in_uint64 {
		print(f490(x), " ")
	}
	println("uint64 xor 1")
	for _, x := range in_uint64 {
		a, b, c := f491(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 1")
	for _, x := range in_uint64 {
		print(f492(x), " ")
	}
	println("uint64 add 2")
	for _, x := range in_uint64 {
		print(f493(x), " ")
	}
	println("uint64 sub 2")
	for _, x := range in_uint64 {
		print(f494(x), " ")
	}
	println("uint64 and 2")
	for _, x := range in_uint64 {
		print(f495(x), " ")
	}
	println("uint64 or 2")
	for _, x := range in_uint64 {
		print(f496(x), " ")
	}
	println("uint64 xor 2")
	for _, x := range in_uint64 {
		a, b, c := f497(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 2")
	for _, x := range in_uint64 {
		print(f498(x), " ")
	}
	println("uint64 add 4095")
	for _, x := range in_uint64 {
		print(f499(x), " ")
	}
	println("uint64 sub 4095")
	for _, x := range in_uint64 {
		print(f500(x), " ")
	}
	println("uint64 and 4095")
	for _, x := range in_uint64 {
		print(f501(x), " ")
	}
	println("uint64 or 4095")
	for _, x := range in_uint64 {
		print(f502(x), " ")
	}
	println("uint64 xor 4095")
	for _, x := range in_uint64 {
		a, b, c := f503(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 4095")
	for _, x := range in_uint64 {
		print(f504(x), " ")
	}
	println("uint64 add 4096")
	for _, x := range in_uint64 {
		print(f505(x), " ")
	}
	println("uint64 sub 4096")
	for _, x := range in_uint64 {
		print(f506(x), " ")
	}
	println("uint64 and 4096")
	for _, x := range in_uint64 {
		print(f507(x), " ")
	}
	println("uint64 or 4096")
	for _, x := range in_uint64 {
		print(f508(x), " ")
	}
	println("uint64 xor 4096")
	for _, x := range in_uint64 {
		a, b, c := f509(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 4096")
	for _, x := range in_uint64 {
		print(f510(x), " ")
	}
	println("uint64 add 4097")
	for _, x := range in_uint64 {
		print(f511(x), " ")
	}
	println("uint64 sub 4097")
	for _, x := range in_uint64 {
		print(f512(x), " ")
	}
	println("uint64 and 4097")
	for _, x := range in_uint64 {
		print(f513(x), " ")
	}
	println("uint64 or 4097")
	for _, x := range in_uint64 {
		print(f514(x), " ")
	}
	println("uint64 xor 4097")
	for _, x := range in_uint64 {
		a, b, c := f515(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 4097")
	for _, x := range in_uint64 {
		print(f516(x), " ")
	}
	println("uint64 add 16773120")
	for _, x := range in_uint64 {
		print(f517(x), " ")
	}
	println("uint64 sub 16773120")
	for _, x := range in_uint64 {
		print(f518(x), " ")
	}
	println("uint64 and 16773120")
	for _, x := range in_uint64 {
		print(f519(x), " ")
	}
	println("uint64 or 16773120")
	for _, x := range in_uint64 {
		print(f520(x), " ")
	}
	println("uint64 xor 16773120")
	for _, x := range in_uint64 {
		a, b, c := f521(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 16773120")
	for _, x := range in_uint64 {
		print(f522(x), " ")
	}
	println("uint64 add 16777216")
	for _, x := range in_uint64 {
		print(f523(x), " ")
	}
	println("uint64 sub 16777216")
	for _, x := range in_uint64 {
		print(f524(x), " ")
	}
	println("uint64 and 16777216")
	for _, x := range in_uint64 {
		print(f525(x), " ")
	}
	println("uint64 or 16777216")
	for _, x := range in_uint64 {
		print(f526(x), " ")
	}
	println("uint64 xor 16777216")
	for _, x := range in_uint64 {
		a, b, c := f527(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 16777216")
	for _, x := range in_uint64 {
		print(f528(x), " ")
	}
	println("uint64 add 18446744073709551614")
	for _, x := range in_uint64 {
		print(f529(x), " ")
	}
	println("uint64 sub 18446744073709551614")
	for _, x := range in_uint64 {
		print(f530(x), " ")
	}
	println("uint64 and 18446744073709551614")
	for _, x := range in_uint64 {
		print(f531(x), " ")
	}
	println("uint64 or 18446744073709551614")
	for _, x := range in_uint64 {
		print(f532(x), " ")
	}
	println("uint64 xor 18446744073709551614")
	for _, x := range in_uint64 {
		a, b, c := f533(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 18446744073709551614")
	for _, x := range in_uint64 {
		print(f534(x), " ")
	}
	println("uint64 add 18446744073709551615")
	for _, x := range in_uint64 {
		print(f535(x), " ")
	}
	println("uint64 sub 18446744073709551615")
	for _, x := range in_uint64 {
		print(f536(x), " ")
	}
	println("uint64 and 18446744073709551615")
	for _, x := range in_uint64 {
		print(f537(x), " ")
	}
	println("uint64 or 18446744073709551615")
	for _, x := range in_uint64 {
		print(f538(x), " ")
	}
	println("uint64 xor 18446744073709551615")
	for _, x := range in_uint64 {
		a, b, c := f539(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 18446744073709551615")
	for _, x := range in_uint64 {
		print(f540(x), " ")
	}
	println("uint64 add 9223372036854775808")
	for _, x := range in_uint64 {
		print(f541(x), " ")
	}
	println("uint64 sub 9223372036854775808")
	for _, x := range in_uint64 {
		print(f542(x), " ")
	}
	println("uint64 and 9223372036854775808")
	for _, x := range in_uint64 {
		print(f543(x), " ")
	}
	println("uint64 or 9223372036854775808")
	for _, x := range in_uint64 {
		print(f544(x), " ")
	}
	println("uint64 xor 9223372036854775808")
	for _, x := range in_uint64 {
		a, b, c := f545(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 9223372036854775808")
	for _, x := range in_uint64 {
		print(f546(x), " ")
	}
	println("uint64 add 9223372036854775807")
	for _, x := range in_uint64 {
		print(f547(x), " ")
	}
	println("uint64 sub 9223372036854775807")
	for _, x := range in_uint64 {
		print(f548(x), " ")
	}
	println("uint64 and 9223372036854775807")
	for _, x := range in_uint64 {
		print(f549(x), " ")
	}
	println("uint64 or 9223372036854775807")
	for _, x := range in_uint64 {
		print(f550(x), " ")
	}
	println("uint64 xor 9223372036854775807")
	for _, x := range in_uint64 {
		a, b, c := f551(x)
		print(a, b, c, " ")
	}
	println("uint64 cmp 9223372036854775807")
}
