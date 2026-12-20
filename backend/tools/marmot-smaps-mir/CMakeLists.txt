# The lit tests' driver of the LLVM stack map pass over MIR (not installed).
add_executable(marmot-smaps-mir marmot-smaps-mir.cpp)
if(MARMOT_STATIC)
  target_link_libraries(marmot-smaps-mir PRIVATE MarmotDriver ${MARMOT_LLVM_LIBS} LLVMMIRParser)
else()
  target_link_libraries(marmot-smaps-mir PRIVATE MarmotDriver ${MARMOT_LLVM_LIBS})
endif()
