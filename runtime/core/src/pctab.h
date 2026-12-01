// pctab.h: the pc table, read in C without allocation or locks, so that
// signal handlers can use it (async preemption's safe-point check,
// preempt.c; the fatal signal report, fatal.c). pctab.c.

#ifndef MARMOT_PCTAB_H
#define MARMOT_PCTAB_H

#include "internal.h"

extern const uint8_t *pt;
extern uintptr_t pt_len, pt_base;
extern uint32_t pt_nfuncs, pt_nfiles, pt_ndirs, pt_npkgs, pt_quantum, pt_text_end;
extern uint32_t pt_func_off, pt_file_off, pt_dir_off, pt_pkg_off, pt_line_off, pt_str_off;
extern uint32_t pt_ninl, pt_inl_idx, pt_inl_off;

// pt_init reads the running binary's table header once; false: no table.
bool pt_init(void);
uint32_t pt_u32(uint32_t off);
uint32_t pt_uvar(uint32_t *off);
void pt_record(uint32_t off, uint32_t tab, uint32_t ntab, const char **prefix, const char **rest);

// One logical frame at a pc: the function (package prefix and name), its
// file (directory prefix and name; "" and line 0 for code without lines),
// and the start of the physical function.
typedef struct {
  const char *pkg, *name, *dir, *file;
  uint32_t line;
  uintptr_t entry;
} pt_frame;

// pt_frames stores the logical frames at pc (an address inside a function),
// innermost first: the calls inlined at pc, then the function. It returns
// how many it stored (at most max; max when the chain is deeper), or 0 for
// a pc outside the table.
int pt_frames(uintptr_t pc, pt_frame *out, int max);

// pt_contains reports whether pc is in the code the table describes.
bool pt_contains(uintptr_t pc);

#endif
