#ifndef OLLAMAX_XGRAMMAR_H
#define OLLAMAX_XGRAMMAR_H

#include <stddef.h>
#include <stdint.h>

#if defined(_WIN32)
#if defined(OLLAMAX_XGRAMMAR_BUILD)
#define OLLAMAX_XGRAMMAR_API __declspec(dllexport)
#else
#define OLLAMAX_XGRAMMAR_API __declspec(dllimport)
#endif
#else
#define OLLAMAX_XGRAMMAR_API __attribute__((visibility("default")))
#endif

#ifdef __cplusplus
extern "C" {
#endif

typedef struct ollamax_xgrammar_compiler ollamax_xgrammar_compiler;
typedef struct ollamax_xgrammar_matcher ollamax_xgrammar_matcher;

// The pinned xgrammar release the library was built from.
OLLAMAX_XGRAMMAR_API const char* ollamax_xgrammar_version(void);

OLLAMAX_XGRAMMAR_API const char* ollamax_xgrammar_last_error(void);

OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_compiler_new(
    const char* token_data,
    size_t token_data_size,
    const uint64_t* token_offsets,
    size_t token_count,
    int32_t vocab_size,
    const int32_t* stop_token_ids,
    size_t stop_token_count,
    int32_t max_threads,
    int64_t cache_bytes,
    ollamax_xgrammar_compiler** compiler);
OLLAMAX_XGRAMMAR_API void ollamax_xgrammar_compiler_free(ollamax_xgrammar_compiler* compiler);

// Compiles a structural tag into a matcher.
OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_matcher_new(
    ollamax_xgrammar_compiler* compiler,
    const char* source,
    size_t source_size,
    ollamax_xgrammar_matcher** matcher);
OLLAMAX_XGRAMMAR_API void ollamax_xgrammar_matcher_free(ollamax_xgrammar_matcher* matcher);

OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_matcher_fill(
    ollamax_xgrammar_matcher* matcher,
    int32_t* bitmask,
    size_t bitmask_words,
    int* needs_apply);
OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_matcher_accept(
    ollamax_xgrammar_matcher* matcher,
    int32_t token_id,
    int* accepted);
OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_matcher_rollback(
    ollamax_xgrammar_matcher* matcher,
    int32_t num_tokens);
OLLAMAX_XGRAMMAR_API int ollamax_xgrammar_matcher_is_terminated(
    ollamax_xgrammar_matcher* matcher,
    int* terminated);

#ifdef __cplusplus
}
#endif

#endif
