#ifndef OLLAMAX_XGRAMMAR_DYNAMIC_H
#define OLLAMAX_XGRAMMAR_DYNAMIC_H

#include "native/xgrammar.h"

typedef struct ollamax_xgrammar_dynamic_handle {
    void* ctx;
} ollamax_xgrammar_dynamic_handle;

int ollamax_xgrammar_dynamic_load(ollamax_xgrammar_dynamic_handle* handle, const char* path);
const char* ollamax_xgrammar_dynamic_version(void);
const char* ollamax_xgrammar_dynamic_error(void);

int ollamax_xgrammar_dynamic_compiler_new(
    const char*, size_t, const uint64_t*, size_t, int32_t,
    const int32_t*, size_t, int32_t, int64_t, ollamax_xgrammar_compiler**, char**);
void ollamax_xgrammar_dynamic_compiler_free(ollamax_xgrammar_compiler*);
int ollamax_xgrammar_dynamic_matcher_new(
    ollamax_xgrammar_compiler*, const char*, size_t, ollamax_xgrammar_matcher**, char**);
void ollamax_xgrammar_dynamic_matcher_free(ollamax_xgrammar_matcher*);
int ollamax_xgrammar_dynamic_matcher_fill(ollamax_xgrammar_matcher*, int32_t*, size_t, int*, char**);
int ollamax_xgrammar_dynamic_matcher_accept(ollamax_xgrammar_matcher*, int32_t, int*, char**);
int ollamax_xgrammar_dynamic_matcher_rollback(ollamax_xgrammar_matcher*, int32_t, char**);
int ollamax_xgrammar_dynamic_matcher_is_terminated(ollamax_xgrammar_matcher*, int*, char**);

#endif
