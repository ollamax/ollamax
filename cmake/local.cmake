# Local Ollamax superbuild targets.
#
# This file keeps the repository-root CMake project focused on orchestration:
# it builds a runnable local Ollamax payload by delegating llama.cpp work to the
# llama/server CMake project and building the Go binary into a matching layout.

include(ExternalProject)

set(OLLAMAX_LLAMA_BACKENDS "" CACHE STRING
    "Semicolon-separated llama-server GPU backends to build: cuda_v12;cuda_v13;rocm_v7_1;rocm_v7_2;vulkan;cuda_jetpack6")
set(_ollamax_mlx_backends_doc "Semicolon-separated MLX backends to build: cuda_v13;metal_v3;metal_v4")
set(OLLAMAX_VERSION "0.0.0" CACHE STRING "Ollamax version embedded in the local Go binary")
set(OLLAMAX_GO_EXTRA_LDFLAGS "" CACHE STRING "Additional flags for the Ollamax Go linker")
set(OLLAMAX_PAYLOAD_INSTALL_PREFIX "${CMAKE_BINARY_DIR}" CACHE PATH
    "Build-time staging prefix for nested Ollamax native payloads")
set(OLLAMAX_MLX_PAYLOAD_INSTALL_PREFIX "" CACHE PATH
    "Optional separate staging prefix for the MLX overlay payload")
# Packagers may use compatible binaries in place of the pinned sources.
set(OLLAMAX_BINARY_MLX_C_LIBRARY "" CACHE FILEPATH
    "Path to a compatible MLX-C binary")
set(OLLAMAX_BINARY_XGRAMMAR_LIBRARY "" CACHE FILEPATH
    "Path to a compatible XGrammar binary")
set(OLLAMAX_BINARY_MLX_RUNNER_DIR "" CACHE STRING
    "Runtime variant directory for the MLX-C binary")
mark_as_advanced(OLLAMAX_BINARY_MLX_C_LIBRARY OLLAMAX_BINARY_XGRAMMAR_LIBRARY
    OLLAMAX_BINARY_MLX_RUNNER_DIR)

get_filename_component(_ollamax_mlx_base_install_prefix
    "${OLLAMAX_PAYLOAD_INSTALL_PREFIX}" ABSOLUTE BASE_DIR "${CMAKE_BINARY_DIR}")
set(_ollamax_mlx_payload_install_prefix "${_ollamax_mlx_base_install_prefix}")
set(_ollamax_mlx_overlay_package OFF)
if(OLLAMAX_MLX_PAYLOAD_INSTALL_PREFIX)
    get_filename_component(_ollamax_mlx_payload_install_prefix
        "${OLLAMAX_MLX_PAYLOAD_INSTALL_PREFIX}" ABSOLUTE BASE_DIR "${CMAKE_BINARY_DIR}")
    if(NOT "${_ollamax_mlx_payload_install_prefix}" STREQUAL "${_ollamax_mlx_base_install_prefix}")
        set(_ollamax_mlx_overlay_package ON)
    endif()
endif()

string(REGEX REPLACE "^v" "" OLLAMAX_VERSION "${OLLAMAX_VERSION}")

set(OLLAMAX_NATIVE_CONFIG_ARG)
if(CMAKE_CONFIGURATION_TYPES)
    set(OLLAMAX_NATIVE_CONFIG_ARG --config Release)
endif()

set(OLLAMAX_NATIVE_EXTERNAL_OPTIONS)
if(CMAKE_VERSION VERSION_GREATER_EQUAL 3.28)
    list(APPEND OLLAMAX_NATIVE_EXTERNAL_OPTIONS BUILD_JOB_SERVER_AWARE TRUE)
endif()

function(ollamax_check_metal_toolchain output_version)
    find_program(_ollamax_xcrun xcrun)
    if(NOT _ollamax_xcrun)
        message(FATAL_ERROR
            "MLX Metal requires Xcode command line tools. Install Xcode, run "
            "`sudo xcode-select -s /Applications/Xcode.app/Contents/Developer`, "
            "then install the Metal toolchain with "
            "`xcodebuild -downloadComponent MetalToolchain`.")
    endif()

    execute_process(
        COMMAND zsh "-c"
            "echo \"__METAL_VERSION__\" | \"${_ollamax_xcrun}\" -sdk macosx metal -E -x metal -P - 2>/dev/null | tail -1 | tr -d '\n'"
        OUTPUT_VARIABLE _metal_version
        RESULT_VARIABLE _metal_result)
    if(NOT _metal_result EQUAL 0 OR NOT _metal_version MATCHES "^[0-9]+$")
        message(FATAL_ERROR
            "MLX Metal requires Xcode's Metal toolchain. Install Xcode, run "
            "`sudo xcode-select -s /Applications/Xcode.app/Contents/Developer`, "
            "then install the Metal toolchain with "
            "`xcodebuild -downloadComponent MetalToolchain`.")
    endif()

    set(${output_version} "${_metal_version}" PARENT_SCOPE)
endfunction()

function(ollamax_macos_major_version output)
    execute_process(
        COMMAND sw_vers -productVersion
        OUTPUT_VARIABLE _macos_version
        OUTPUT_STRIP_TRAILING_WHITESPACE
        RESULT_VARIABLE _macos_result
        ERROR_QUIET)
    if(_macos_result EQUAL 0)
        string(REGEX MATCH "^[0-9]+(\\.[0-9]+)?" _macos_major "${_macos_version}")
    endif()
    set(${output} "${_macos_major}" PARENT_SCOPE)
endfunction()

function(ollamax_macos_sdk_major_version output)
    execute_process(
        COMMAND xcrun --sdk macosx --show-sdk-version
        OUTPUT_VARIABLE _sdk_version
        OUTPUT_STRIP_TRAILING_WHITESPACE
        RESULT_VARIABLE _sdk_result
        ERROR_QUIET)
    if(_sdk_result EQUAL 0)
        string(REGEX MATCH "^[0-9]+(\\.[0-9]+)?" _sdk_major "${_sdk_version}")
    endif()
    set(${output} "${_sdk_major}" PARENT_SCOPE)
endfunction()

function(ollamax_default_mlx_backends output)
    set(_backends "")
    if(APPLE AND CMAKE_SYSTEM_PROCESSOR STREQUAL "arm64")
        ollamax_check_metal_toolchain(_metal_version)
        ollamax_macos_major_version(_macos_major)
        ollamax_macos_sdk_major_version(_sdk_major)
        if(_macos_major AND _sdk_major
            AND _macos_major VERSION_GREATER_EQUAL 26.2
            AND _sdk_major VERSION_GREATER_EQUAL 26.2)
            set(_backends "metal_v4")
        else()
            set(_backends "metal_v3")
        endif()
        message(STATUS "Defaulting OLLAMAX_MLX_BACKENDS=${_backends} for macOS arm64")
    endif()
    set(${output} "${_backends}" PARENT_SCOPE)
endfunction()

if(OLLAMAX_BINARY_XGRAMMAR_LIBRARY)
    if(NOT EXISTS "${OLLAMAX_BINARY_XGRAMMAR_LIBRARY}")
        message(FATAL_ERROR "XGrammar binary not found: ${OLLAMAX_BINARY_XGRAMMAR_LIBRARY}")
    endif()
    if(NOT XGRAMMAR_VERSION OR XGRAMMAR_VERSION STREQUAL "unknown")
        message(FATAL_ERROR "Set XGRAMMAR_VERSION to the supplied XGrammar library's version")
    endif()
endif()

if(OLLAMAX_BINARY_MLX_C_LIBRARY)
    if(NOT OLLAMAX_BINARY_MLX_RUNNER_DIR MATCHES "^mlx_(metal|cuda)_v[0-9]+$")
        message(FATAL_ERROR "OLLAMAX_BINARY_MLX_RUNNER_DIR must be an mlx_metal_v* or mlx_cuda_v* variant")
    endif()
    if(NOT EXISTS "${OLLAMAX_BINARY_MLX_C_LIBRARY}")
        message(FATAL_ERROR "MLX-C binary not found: ${OLLAMAX_BINARY_MLX_C_LIBRARY}")
    endif()
    if(OLLAMAX_MLX_BACKENDS)
        message(FATAL_ERROR "OLLAMAX_MLX_BACKENDS cannot be set with OLLAMAX_BINARY_MLX_C_LIBRARY")
    endif()
    set(OLLAMAX_MLX_BACKENDS "" CACHE STRING "${_ollamax_mlx_backends_doc}")
elseif(NOT DEFINED OLLAMAX_MLX_BACKENDS)
    ollamax_default_mlx_backends(_ollamax_default_mlx_backends)
    set(OLLAMAX_MLX_BACKENDS "${_ollamax_default_mlx_backends}" CACHE STRING "${_ollamax_mlx_backends_doc}")
else()
    set(OLLAMAX_MLX_BACKENDS "${OLLAMAX_MLX_BACKENDS}" CACHE STRING "${_ollamax_mlx_backends_doc}")
endif()

if(OLLAMAX_MLX_BACKENDS AND _ollamax_mlx_overlay_package)
    add_custom_target(ollamax-mlx-overlay-clean
        COMMAND ${CMAKE_COMMAND} -E rm -rf "${_ollamax_mlx_payload_install_prefix}"
        COMMENT "Cleaning MLX overlay staging directory")
endif()

if(NOT OLLAMAX_HAVE_LLAMA_SERVER)
    if(OLLAMAX_LLAMA_BACKENDS)
        message(FATAL_ERROR "llama/server is required when OLLAMAX_LLAMA_BACKENDS is set")
    endif()
    if(NOT OLLAMAX_MLX_BACKENDS)
        message(FATAL_ERROR "llama/server is required for local Ollamax builds")
    endif()
else()
    file(READ "${CMAKE_SOURCE_DIR}/LLAMA_CPP_VERSION" OLLAMAX_LLAMA_CPP_GIT_TAG)
    string(STRIP "${OLLAMAX_LLAMA_CPP_GIT_TAG}" OLLAMAX_LLAMA_CPP_GIT_TAG)
    include(${CMAKE_SOURCE_DIR}/llama/compat/compat.cmake)
    if(DEFINED FETCHCONTENT_SOURCE_DIR_LLAMA_CPP AND NOT "${FETCHCONTENT_SOURCE_DIR_LLAMA_CPP}" STREQUAL "")
        get_filename_component(OLLAMAX_LLAMA_CPP_SOURCE_DIR
            "${FETCHCONTENT_SOURCE_DIR_LLAMA_CPP}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using llama.cpp source override: ${OLLAMAX_LLAMA_CPP_SOURCE_DIR}")
        add_custom_target(ollamax-llama-cpp-source)
    elseif(DEFINED ENV{OLLAMAX_LLAMA_CPP_SOURCE})
        get_filename_component(OLLAMAX_LLAMA_CPP_SOURCE_DIR
            "$ENV{OLLAMAX_LLAMA_CPP_SOURCE}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using local llama.cpp source: ${OLLAMAX_LLAMA_CPP_SOURCE_DIR}")
        add_custom_target(ollamax-llama-cpp-source)
    else()
        set(OLLAMAX_LLAMA_CPP_SOURCE_DIR "${CMAKE_BINARY_DIR}/_deps/llama_cpp-src")
        ExternalProject_Add(ollamax-llama-cpp-source
            GIT_REPOSITORY "https://github.com/ggml-org/llama.cpp.git"
            GIT_TAG ${OLLAMAX_LLAMA_CPP_GIT_TAG}
            GIT_SHALLOW TRUE
            SOURCE_DIR ${OLLAMAX_LLAMA_CPP_SOURCE_DIR}
            CONFIGURE_COMMAND ""
            BUILD_COMMAND ""
            INSTALL_COMMAND ""
            PATCH_COMMAND ${OLLAMAX_LLAMA_CPP_COMPAT_PATCH_COMMAND}
            USES_TERMINAL_DOWNLOAD TRUE
            USES_TERMINAL_PATCH TRUE)
    endif()
endif()

set(_mlx_source_targets)
if(OLLAMAX_MLX_BACKENDS)
    file(READ "${CMAKE_SOURCE_DIR}/MLX_VERSION" OLLAMAX_MLX_GIT_TAG)
    string(STRIP "${OLLAMAX_MLX_GIT_TAG}" OLLAMAX_MLX_GIT_TAG)
    file(READ "${CMAKE_SOURCE_DIR}/MLX_C_VERSION" OLLAMAX_MLX_C_GIT_TAG)
    string(STRIP "${OLLAMAX_MLX_C_GIT_TAG}" OLLAMAX_MLX_C_GIT_TAG)

    # Apply carried MLX and MLX-C patches to fetched sources and local overrides.
    find_package(Git REQUIRED)
    set(OLLAMAX_MLX_COMPAT_PATCH_COMMAND
        ${CMAKE_COMMAND}
            -DPATCH_DIR=${CMAKE_SOURCE_DIR}/mlx/compat/mlx
            -DPATCH_LABEL=mlx/compat/mlx
            -P ${CMAKE_SOURCE_DIR}/cmake/apply-git-patches.cmake
        CACHE INTERNAL "MLX carry patches")

    set(_mlx_source_override FALSE)
    if(DEFINED FETCHCONTENT_SOURCE_DIR_MLX AND NOT "${FETCHCONTENT_SOURCE_DIR_MLX}" STREQUAL "")
        get_filename_component(OLLAMAX_MLX_SOURCE_DIR
            "${FETCHCONTENT_SOURCE_DIR_MLX}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using MLX source override: ${OLLAMAX_MLX_SOURCE_DIR}")
        set(_mlx_source_override TRUE)
    elseif(DEFINED ENV{OLLAMAX_MLX_SOURCE})
        get_filename_component(OLLAMAX_MLX_SOURCE_DIR
            "$ENV{OLLAMAX_MLX_SOURCE}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using local MLX source: ${OLLAMAX_MLX_SOURCE_DIR}")
        set(_mlx_source_override TRUE)
    else()
        set(OLLAMAX_MLX_SOURCE_DIR "${CMAKE_BINARY_DIR}/_deps/mlx-src")
        ExternalProject_Add(ollamax-mlx-source
            GIT_REPOSITORY "https://github.com/ml-explore/mlx.git"
            GIT_TAG ${OLLAMAX_MLX_GIT_TAG}
            # MLX uses commit hashes while we track closely; switch to shallow when MLX pins move to tags.
            GIT_SHALLOW FALSE
            SOURCE_DIR ${OLLAMAX_MLX_SOURCE_DIR}
            CONFIGURE_COMMAND ""
            BUILD_COMMAND ""
            INSTALL_COMMAND ""
            PATCH_COMMAND ${OLLAMAX_MLX_COMPAT_PATCH_COMMAND}
            USES_TERMINAL_DOWNLOAD TRUE
            USES_TERMINAL_PATCH TRUE)
        list(APPEND _mlx_source_targets ollamax-mlx-source)
    endif()

    if(_mlx_source_override)
        add_custom_target(ollamax-mlx-override-patch
            COMMAND ${OLLAMAX_MLX_COMPAT_PATCH_COMMAND}
            WORKING_DIRECTORY ${OLLAMAX_MLX_SOURCE_DIR}
            COMMENT "Applying carried MLX patches to ${OLLAMAX_MLX_SOURCE_DIR}"
            VERBATIM)
        list(APPEND _mlx_source_targets ollamax-mlx-override-patch)
    endif()

    set(OLLAMAX_MLX_C_COMPAT_PATCH_COMMAND
        ${CMAKE_COMMAND}
            -DPATCH_DIR=${CMAKE_SOURCE_DIR}/mlx/compat/mlx-c
            -DPATCH_LABEL=mlx/compat/mlx-c
            -P ${CMAKE_SOURCE_DIR}/cmake/apply-git-patches.cmake
        CACHE INTERNAL "MLX-C carry patches")

    set(_mlx_c_source_override FALSE)
    if(DEFINED "FETCHCONTENT_SOURCE_DIR_MLX-C" AND NOT "${FETCHCONTENT_SOURCE_DIR_MLX-C}" STREQUAL "")
        get_filename_component(OLLAMAX_MLX_C_SOURCE_DIR
            "${FETCHCONTENT_SOURCE_DIR_MLX-C}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using MLX-C source override: ${OLLAMAX_MLX_C_SOURCE_DIR}")
        set(_mlx_c_source_override TRUE)
    elseif(DEFINED ENV{OLLAMAX_MLX_C_SOURCE})
        get_filename_component(OLLAMAX_MLX_C_SOURCE_DIR
            "$ENV{OLLAMAX_MLX_C_SOURCE}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using local MLX-C source: ${OLLAMAX_MLX_C_SOURCE_DIR}")
        set(_mlx_c_source_override TRUE)
    else()
        set(OLLAMAX_MLX_C_SOURCE_DIR "${CMAKE_BINARY_DIR}/_deps/mlx-c-src")
        ExternalProject_Add(ollamax-mlx-c-source
            GIT_REPOSITORY "https://github.com/ml-explore/mlx-c.git"
            GIT_TAG ${OLLAMAX_MLX_C_GIT_TAG}
            # MLX-C uses commit hashes while we track closely; switch to shallow when MLX-C pins move to tags.
            GIT_SHALLOW FALSE
            SOURCE_DIR ${OLLAMAX_MLX_C_SOURCE_DIR}
            CONFIGURE_COMMAND ""
            BUILD_COMMAND ""
            INSTALL_COMMAND ""
            PATCH_COMMAND ${OLLAMAX_MLX_C_COMPAT_PATCH_COMMAND}
            USES_TERMINAL_DOWNLOAD TRUE
            USES_TERMINAL_PATCH TRUE)
        list(APPEND _mlx_source_targets ollamax-mlx-c-source)
    endif()
    if(_mlx_c_source_override)
        # Source overrides bypass the ExternalProject patch step, so patches
        # have to be applied to the override checkout as well. The
        # applier is idempotent, which keeps repeated builds safe.
        add_custom_target(ollamax-mlx-c-override-patch
            COMMAND ${OLLAMAX_MLX_C_COMPAT_PATCH_COMMAND}
            WORKING_DIRECTORY ${OLLAMAX_MLX_C_SOURCE_DIR}
            COMMENT "Applying carried MLX-C patches to ${OLLAMAX_MLX_C_SOURCE_DIR}"
            VERBATIM)
        list(APPEND _mlx_source_targets ollamax-mlx-c-override-patch)
    endif()
    # XGrammar has no pre-fetch: without an override each variant's build
    # clones it via FetchContent.
    if(NOT OLLAMAX_BINARY_XGRAMMAR_LIBRARY AND DEFINED FETCHCONTENT_SOURCE_DIR_XGRAMMAR AND NOT "${FETCHCONTENT_SOURCE_DIR_XGRAMMAR}" STREQUAL "")
        get_filename_component(OLLAMAX_XGRAMMAR_SOURCE_DIR
            "${FETCHCONTENT_SOURCE_DIR_XGRAMMAR}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using XGrammar source override: ${OLLAMAX_XGRAMMAR_SOURCE_DIR}")
    elseif(NOT OLLAMAX_BINARY_XGRAMMAR_LIBRARY AND DEFINED ENV{OLLAMAX_XGRAMMAR_SOURCE})
        get_filename_component(OLLAMAX_XGRAMMAR_SOURCE_DIR
            "$ENV{OLLAMAX_XGRAMMAR_SOURCE}" ABSOLUTE BASE_DIR "${CMAKE_SOURCE_DIR}")
        message(STATUS "Using local XGrammar source: ${OLLAMAX_XGRAMMAR_SOURCE_DIR}")
    endif()

    # Refresh the vendored MLX-C headers once the sources are present. Every MLX
    # backend variant shares this destination in the source tree, so the copy has
    # to happen here rather than in each variant's build.
    add_custom_target(ollamax-mlx-vendor-headers
        COMMAND ${CMAKE_COMMAND}
            -DMLX_C_HEADERS_DIR=${OLLAMAX_MLX_C_SOURCE_DIR}/mlx/c
            -DMLX_C_HEADERS_DEST=${CMAKE_SOURCE_DIR}/mlx/include/mlx/c
            -P "${CMAKE_SOURCE_DIR}/cmake/vendor-mlx-c-headers.cmake"
        DEPENDS ${_mlx_source_targets}
        COMMENT "Vendoring MLX-C headers"
        VERBATIM)
    add_custom_target(ollamax-mlx-sources DEPENDS ollamax-mlx-vendor-headers)
endif()

set(OLLAMAX_BUILD_PARALLEL "" CACHE STRING
    "Number of parallel jobs for nested native builds (empty = use generator default)")

set(_native_parallel_args --parallel)
if(NOT OLLAMAX_BUILD_PARALLEL STREQUAL "")
    list(APPEND _native_parallel_args ${OLLAMAX_BUILD_PARALLEL})
endif()

set(OLLAMAX_NATIVE_BUILD_TOOL_COMMAND
    ${CMAKE_COMMAND} --build <BINARY_DIR> ${_native_parallel_args})
set(OLLAMAX_NATIVE_BUILD_TARGET_ARG --target)
if(CMAKE_GENERATOR MATCHES "Makefiles")
    set(OLLAMAX_NATIVE_BUILD_TOOL_COMMAND
        "$(MAKE)" -C <BINARY_DIR>)
    set(OLLAMAX_NATIVE_BUILD_TARGET_ARG)
endif()

function(ollamax_escape_cmake_list input output)
    string(REPLACE ";" "|" _escaped "${input}")
    set(${output} "${_escaped}" PARENT_SCOPE)
endfunction()

function(ollamax_collect_cache_args_with_prefix prefix output)
    get_cmake_property(_cache_variables CACHE_VARIABLES)
    list(SORT _cache_variables)

    set(_args)
    foreach(_var IN LISTS _cache_variables)
        if(_var MATCHES "^${prefix}")
            ollamax_escape_cmake_list("${${_var}}" _value)
            list(APPEND _args "-D${_var}=${_value}")
        endif()
    endforeach()

    set(${output} "${_args}" PARENT_SCOPE)
endfunction()

function(ollamax_append_cache_arg_if_set output name)
    if(DEFINED ${name} AND NOT "${${name}}" STREQUAL "")
        ollamax_escape_cmake_list("${${name}}" _value)
        set(${output} ${${output}} "-D${name}=${_value}" PARENT_SCOPE)
    endif()
endfunction()

function(ollamax_cache_arg_is_set name output)
    if(DEFINED ${name} AND NOT "${${name}}" STREQUAL "")
        set(${output} TRUE PARENT_SCOPE)
    else()
        set(${output} FALSE PARENT_SCOPE)
    endif()
endfunction()

function(ollamax_backend_cuda_major backend output)
    if("${backend}" MATCHES "^cuda_v([0-9]+)$")
        set(${output} "${CMAKE_MATCH_1}" PARENT_SCOPE)
    else()
        set(${output} "" PARENT_SCOPE)
    endif()
endfunction()

function(ollamax_find_windows_cuda_root major output)
    if(NOT WIN32 OR "${major}" STREQUAL "")
        set(${output} "" PARENT_SCOPE)
        return()
    endif()

    execute_process(
        COMMAND ${CMAKE_COMMAND} -E environment
        OUTPUT_VARIABLE _environment)
    string(REPLACE "\r\n" "\n" _environment "${_environment}")
    string(REPLACE "\r" "\n" _environment "${_environment}")
    string(REGEX MATCHALL "CUDA_PATH_V${major}_[0-9]+=[^\n]*" _matches "${_environment}")

    set(_best_minor -1)
    set(_best_root "")
    foreach(_entry IN LISTS _matches)
        if(_entry MATCHES "^CUDA_PATH_V${major}_([0-9]+)=(.*)$")
            set(_minor "${CMAKE_MATCH_1}")
            set(_root "${CMAKE_MATCH_2}")
            if(_minor GREATER _best_minor)
                set(_best_minor ${_minor})
                set(_best_root "${_root}")
            endif()
        endif()
    endforeach()

    if(_best_root STREQUAL "" AND DEFINED ENV{CUDA_PATH})
        set(_cuda_path "$ENV{CUDA_PATH}")
        if(EXISTS "${_cuda_path}/version.json")
            file(READ "${_cuda_path}/version.json" _version_json)
            if(_version_json MATCHES "\"cuda\"[ \t\r\n]*:[ \t\r\n]*\"${major}\\.")
                set(_best_root "${_cuda_path}")
            endif()
        endif()
    endif()

    set(${output} "${_best_root}" PARENT_SCOPE)
endfunction()

function(ollamax_append_cuda_toolkit_args output backend)
    # If CUDAToolkit_ROOT is already explicitly set, just forward it.
    ollamax_append_cache_arg_if_set(${output} CUDAToolkit_ROOT)
    if(NOT DEFINED CUDAToolkit_ROOT OR "${CUDAToolkit_ROOT}" STREQUAL "")
        # Auto-discover CUDA toolkit for the requested backend version on Windows.
        ollamax_backend_cuda_major("${backend}" _cuda_major)
        ollamax_find_windows_cuda_root("${_cuda_major}" _cuda_root)
        if(NOT "${_cuda_root}" STREQUAL "")
            ollamax_escape_cmake_list("${_cuda_root}" _value)
            set(${output} ${${output}} "-DCUDAToolkit_ROOT=${_value}" PARENT_SCOPE)
        endif()
    endif()
endfunction()

function(ollamax_llama_cuda_preset backend output)
    ollamax_cache_arg_is_set(CMAKE_CUDA_ARCHITECTURES _has_cuda_arch)
    if(_has_cuda_arch)
        set(_preset "llama_${backend}_user_arch")
    elseif(WIN32)
        set(_preset "llama_${backend}_windows")
    else()
        set(_preset "llama_${backend}_linux")
    endif()
    set(${output} "${_preset}" PARENT_SCOPE)
endfunction()

function(ollamax_mlx_cuda_preset output)
    ollamax_cache_arg_is_set(MLX_CUDA_ARCHITECTURES _has_mlx_arch)
    ollamax_cache_arg_is_set(CMAKE_CUDA_ARCHITECTURES _has_cuda_arch)
    if(_has_mlx_arch OR _has_cuda_arch)
        set(_preset "mlx_cuda_v13_user_arch")
    elseif(WIN32)
        set(_preset "mlx_cuda_v13_windows")
    else()
        set(_preset "mlx_cuda_v13_linux")
    endif()
    set(${output} "${_preset}" PARENT_SCOPE)
endfunction()

function(ollamax_rocm_preset backend output)
    ollamax_cache_arg_is_set(AMDGPU_TARGETS _has_amdgpu_targets)
    ollamax_cache_arg_is_set(CMAKE_HIP_ARCHITECTURES _has_hip_arch)
    if(_has_amdgpu_targets OR _has_hip_arch)
        if(backend STREQUAL "rocm_v7_1" AND NOT WIN32)
            message(FATAL_ERROR "OLLAMAX_LLAMA_BACKENDS=rocm_v7_1 is only supported for Windows ROCm builds")
        elseif(backend STREQUAL "rocm_v7_2" AND WIN32)
            message(FATAL_ERROR "OLLAMAX_LLAMA_BACKENDS=rocm_v7_2 is only supported for Linux ROCm builds")
        endif()
    elseif(backend STREQUAL "rocm_v7_1")
        if(NOT WIN32)
            message(FATAL_ERROR "OLLAMAX_LLAMA_BACKENDS=rocm_v7_1 is only supported for Windows ROCm builds")
        endif()
        set(_preset "${backend}_windows")
    elseif(backend STREQUAL "rocm_v7_2")
        if(WIN32)
            message(FATAL_ERROR "OLLAMAX_LLAMA_BACKENDS=rocm_v7_2 is only supported for Linux ROCm builds")
        endif()
        set(_preset "${backend}_linux")
    else()
        message(FATAL_ERROR "Unknown ROCm backend '${backend}'")
    endif()
    if(_has_amdgpu_targets OR _has_hip_arch)
        set(_preset "${backend}_user_arch")
    endif()
    set(${output} "${_preset}" PARENT_SCOPE)
endfunction()

function(ollamax_add_llama_server_build name)
    cmake_parse_arguments(ARG "" "PRESET;RUNNER_DIR" "TARGETS;CMAKE_ARGS" ${ARGN})
    if(NOT ARG_TARGETS)
        message(FATAL_ERROR "ollamax_add_llama_server_build(${name}) requires TARGETS")
    endif()

    if(WIN32 AND name STREQUAL "vulkan")
        # The Vulkan shader generator nests deeply enough to hit Windows MAX_PATH.
        set(_build_dir ${CMAKE_BINARY_DIR}/ls-vk)
    else()
        set(_build_dir ${CMAKE_BINARY_DIR}/llama-server-${name})
    endif()
    ollamax_collect_cache_args_with_prefix("GGML_" _ggml_cache_args)
    ollamax_collect_cache_args_with_prefix("LLAMA_" _llama_cache_args)
    set(_cmake_args
        -DCMAKE_BUILD_TYPE=${CMAKE_BUILD_TYPE}
        -DCMAKE_INSTALL_PREFIX=${OLLAMAX_PAYLOAD_INSTALL_PREFIX}
        -DOLLAMAX_LIB_DIR:STRING=${OLLAMAX_LIB_DIR}
        -DOLLAMAX_RUNNER_DIR=${ARG_RUNNER_DIR}
        -DFETCHCONTENT_SOURCE_DIR_LLAMA_CPP=${OLLAMAX_LLAMA_CPP_SOURCE_DIR}
        -DOLLAMAX_LLAMA_CPP_SKIP_COMPAT_PATCH=ON
        -DGGML_NATIVE=OFF
        -DGGML_OPENMP=OFF
        ${ARG_CMAKE_ARGS}
        ${_ggml_cache_args}
        ${_llama_cache_args}
    )

    if(APPLE)
        if(CMAKE_OSX_ARCHITECTURES)
            list(APPEND _cmake_args
                -DCMAKE_OSX_ARCHITECTURES=${CMAKE_OSX_ARCHITECTURES})
        endif()
        if(CMAKE_OSX_DEPLOYMENT_TARGET)
            list(APPEND _cmake_args
                -DCMAKE_OSX_DEPLOYMENT_TARGET=${CMAKE_OSX_DEPLOYMENT_TARGET})
        endif()
    endif()
    # Visual Studio requires -T toolset override to select the correct CUDA toolkit.
    # MSBuild's CUDA integration ignores -DCUDAToolkit_ROOT for nvcc selection.
    # Prefer user-specified CUDAToolkit_ROOT before falling back to auto-discovery.
    set(_generator_args)
    if(WIN32 AND CMAKE_GENERATOR MATCHES "Visual Studio")
        set(_cuda_root "${CUDAToolkit_ROOT}")
        if("${_cuda_root}" STREQUAL "")
            ollamax_backend_cuda_major("${name}" _cuda_major)
            ollamax_find_windows_cuda_root("${_cuda_major}" _cuda_root)
        endif()
        if(NOT "${_cuda_root}" STREQUAL "")
            list(APPEND _generator_args -T cuda=${_cuda_root})
        endif()
    endif()
    set(_configure_command ${CMAKE_COMMAND}
        ${_generator_args}
        -S ${CMAKE_SOURCE_DIR}/llama/server
        -B <BINARY_DIR>
        ${_cmake_args})
    if(ARG_PRESET)
        set(_configure_command ${CMAKE_COMMAND}
            ${_generator_args}
            -S ${CMAKE_SOURCE_DIR}/llama/server
            --preset ${ARG_PRESET}
            -B <BINARY_DIR>
            ${_cmake_args})
    endif()
    ExternalProject_Add(ollamax-llama-server-${name}
        SOURCE_DIR ${CMAKE_SOURCE_DIR}/llama/server
        BINARY_DIR ${_build_dir}
        CONFIGURE_COMMAND ${_configure_command}
        BUILD_COMMAND ${OLLAMAX_NATIVE_BUILD_TOOL_COMMAND}
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            ${OLLAMAX_NATIVE_BUILD_TARGET_ARG} ${ARG_TARGETS}
        INSTALL_COMMAND ${CMAKE_COMMAND} --install <BINARY_DIR>
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            --component llama-server
        DEPENDS ollamax-llama-cpp-source
        LIST_SEPARATOR |
        # ExternalProject cannot reliably infer when nested FetchContent
        # sources, compat patches, or forwarded GGML/LLAMA cache settings need
        # a rebuild. Always entering the sub-build keeps direct `cmake --build`
        # iteration correct; the nested generator still performs incremental
        # compilation.
        BUILD_ALWAYS TRUE
        ${OLLAMAX_NATIVE_EXTERNAL_OPTIONS}
        USES_TERMINAL_CONFIGURE TRUE
        USES_TERMINAL_BUILD TRUE
        USES_TERMINAL_INSTALL TRUE)
endfunction()

function(ollamax_add_mlx_build name)
    cmake_parse_arguments(ARG "" "PRESET;RUNNER_DIR" "CMAKE_ARGS" ${ARGN})
    if(NOT ARG_RUNNER_DIR)
        message(FATAL_ERROR "ollamax_add_mlx_build(${name}) requires RUNNER_DIR")
    endif()

    set(_build_dir ${CMAKE_BINARY_DIR}/${ARG_RUNNER_DIR})
    ollamax_collect_cache_args_with_prefix("MLX_" _mlx_cache_args)
    set(_cmake_args
        -DCMAKE_BUILD_TYPE=${CMAKE_BUILD_TYPE}
        -DCMAKE_INSTALL_PREFIX=${_ollamax_mlx_base_install_prefix}
        -DOLLAMAX_LIB_DIR:STRING=${OLLAMAX_LIB_DIR}
        -DOLLAMAX_RUNNER_DIR=${ARG_RUNNER_DIR}
        -DOLLAMAX_SOURCE_DIR=${CMAKE_SOURCE_DIR}
        -DFETCHCONTENT_SOURCE_DIR_MLX=${OLLAMAX_MLX_SOURCE_DIR}
        -DFETCHCONTENT_SOURCE_DIR_MLX-C=${OLLAMAX_MLX_C_SOURCE_DIR}
        -DOLLAMAX_MLX_GENERATE_WRAPPERS=OFF
        -DOLLAMAX_MLX_OVERLAY_PACKAGE=${_ollamax_mlx_overlay_package}
        ${ARG_CMAKE_ARGS}
        ${_mlx_cache_args}
    )
    if(OLLAMAX_XGRAMMAR_SOURCE_DIR)
        list(APPEND _cmake_args
            -DFETCHCONTENT_SOURCE_DIR_XGRAMMAR=${OLLAMAX_XGRAMMAR_SOURCE_DIR})
    endif()
    foreach(_arg IN ITEMS OLLAMAX_BINARY_XGRAMMAR_LIBRARY XGRAMMAR_INCLUDE_DIR DLPACK_INCLUDE_DIR XGRAMMAR_VERSION)
        ollamax_append_cache_arg_if_set(_cmake_args ${_arg})
    endforeach()
    foreach(_arg IN ITEMS
            BLAS_INCLUDE_DIRS
            LAPACK_INCLUDE_DIRS
            CUDAToolkit_ROOT
            CUDNN_ROOT_DIR
            CUDNN_INCLUDE_PATH
            CUDNN_LIBRARY_PATH
            CMAKE_CUDA_COMPILER
            CMAKE_CUDA_HOST_COMPILER
            CMAKE_INCLUDE_PATH
            CMAKE_LIBRARY_PATH
            CMAKE_PREFIX_PATH)
        ollamax_append_cache_arg_if_set(_cmake_args ${_arg})
    endforeach()

    if(APPLE)
        if(CMAKE_OSX_ARCHITECTURES)
            list(APPEND _cmake_args
                -DCMAKE_OSX_ARCHITECTURES=${CMAKE_OSX_ARCHITECTURES})
        endif()
    endif()
    set(_configure_command ${CMAKE_COMMAND}
        -S ${CMAKE_SOURCE_DIR}/cmake/mlx
        -B <BINARY_DIR>
        ${_cmake_args})
    if(ARG_PRESET)
        set(_configure_command ${CMAKE_COMMAND}
            -S ${CMAKE_SOURCE_DIR}/cmake/mlx
            --preset ${ARG_PRESET}
            -B <BINARY_DIR>
            ${_cmake_args})
    endif()

    set(_install_command)
    list(APPEND _install_command
        ${CMAKE_COMMAND} --install <BINARY_DIR>
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            --prefix "${_ollamax_mlx_payload_install_prefix}"
            --component MLX
        COMMAND ${CMAKE_COMMAND} --install <BINARY_DIR>
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            --prefix "${_ollamax_mlx_payload_install_prefix}"
            --component MLX_VENDOR
        COMMAND ${CMAKE_COMMAND} --install <BINARY_DIR>
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            --prefix "${_ollamax_mlx_base_install_prefix}"
            --component MLX_SHARED)

    set(_mlx_dependencies ollamax-mlx-sources)
    if(_ollamax_mlx_overlay_package)
        list(APPEND _mlx_dependencies ollamax-mlx-overlay-clean)
    endif()

    ExternalProject_Add(ollamax-mlx-${name}
        SOURCE_DIR ${CMAKE_SOURCE_DIR}/cmake/mlx
        BINARY_DIR ${_build_dir}
        CONFIGURE_COMMAND ${_configure_command}
        BUILD_COMMAND ${OLLAMAX_NATIVE_BUILD_TOOL_COMMAND}
            ${OLLAMAX_NATIVE_CONFIG_ARG}
            ${OLLAMAX_NATIVE_BUILD_TARGET_ARG} mlx
            ${OLLAMAX_NATIVE_BUILD_TARGET_ARG} mlxc
            ${OLLAMAX_NATIVE_BUILD_TARGET_ARG} ollamax_xgrammar
        INSTALL_COMMAND ${_install_command}
        DEPENDS ${_mlx_dependencies}
        LIST_SEPARATOR |
        BUILD_ALWAYS TRUE
        ${OLLAMAX_NATIVE_EXTERNAL_OPTIONS}
        USES_TERMINAL_CONFIGURE TRUE
        USES_TERMINAL_BUILD TRUE
        USES_TERMINAL_INSTALL TRUE)
endfunction()

find_program(GO_EXECUTABLE go)

if(GO_EXECUTABLE)
    if(NOT DEFINED OLLAMAX_GO_LICENSE_TARGETS)
        execute_process(
            COMMAND "${GO_EXECUTABLE}" env GOOS
            OUTPUT_VARIABLE _go_license_goos
            OUTPUT_STRIP_TRAILING_WHITESPACE
            COMMAND_ERROR_IS_FATAL ANY)
        execute_process(
            COMMAND "${GO_EXECUTABLE}" env GOARCH
            OUTPUT_VARIABLE _go_license_goarch
            OUTPUT_STRIP_TRAILING_WHITESPACE
            COMMAND_ERROR_IS_FATAL ANY)
        set(OLLAMAX_GO_LICENSE_TARGETS "${_go_license_goos}/${_go_license_goarch}" CACHE STRING
            "Semicolon-separated GOOS/GOARCH targets included in GO_LICENSE")
    endif()

    add_custom_target(ollamax-go-license
        COMMAND ${CMAKE_COMMAND}
            "-DGO_EXECUTABLE=${GO_EXECUTABLE}"
            "-DSOURCE_DIR=${CMAKE_SOURCE_DIR}"
            "-DBINARY_DIR=${CMAKE_BINARY_DIR}"
            "-DOUTPUT_DIR=${OLLAMAX_PAYLOAD_INSTALL_PREFIX}/${OLLAMAX_LIB_DIR}"
            "-DTARGETS=${OLLAMAX_GO_LICENSE_TARGETS}"
            -P "${CMAKE_SOURCE_DIR}/cmake/generate_go_license.cmake"
        BYPRODUCTS "${OLLAMAX_PAYLOAD_INSTALL_PREFIX}/${OLLAMAX_LIB_DIR}/GO_LICENSE"
        COMMENT "Collecting Go licenses"
        VERBATIM)
else()
    add_custom_target(ollamax-go-license
        COMMAND ${CMAKE_COMMAND} -E echo
            "Go executable not found. Install Go or set GO_EXECUTABLE to collect Go licenses."
        COMMAND ${CMAKE_COMMAND} -E false
        COMMENT "Collecting Go licenses"
        VERBATIM)
endif()

if(OLLAMAX_MLX_BACKENDS)
    if(GO_EXECUTABLE AND (NOT APPLE OR CMAKE_SYSTEM_PROCESSOR STREQUAL CMAKE_HOST_SYSTEM_PROCESSOR))
        add_custom_target(ollamax-mlx-generate-wrappers
            COMMAND ${CMAKE_COMMAND} -E env
                CC= CGO_CFLAGS= CGO_CXXFLAGS=
                ${GO_EXECUTABLE} generate ./mlx/...
            WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
            DEPENDS ollamax-mlx-sources
            COMMENT "Regenerating MLX Go wrappers"
            VERBATIM)
    else()
        add_custom_target(ollamax-mlx-generate-wrappers
            COMMAND ${CMAKE_COMMAND} -E echo
                "Cannot regenerate MLX wrappers while Go is unavailable or while cross-compiling"
            COMMAND ${CMAKE_COMMAND} -E false
            DEPENDS ollamax-mlx-sources
            VERBATIM)
    endif()
endif()

if(OLLAMAX_HAVE_LLAMA_SERVER)
    if(NOT OLLAMAX_GO_OUTPUT)
        if(WIN32)
            set(OLLAMAX_GO_OUTPUT ${CMAKE_SOURCE_DIR}/ollamax.exe)
        else()
            set(OLLAMAX_GO_OUTPUT ${CMAKE_SOURCE_DIR}/ollamax)
        endif()
    endif()
    if(NOT IS_ABSOLUTE "${OLLAMAX_GO_OUTPUT}")
        set(OLLAMAX_GO_OUTPUT "${CMAKE_SOURCE_DIR}/${OLLAMAX_GO_OUTPUT}")
    endif()
    get_filename_component(OLLAMAX_GO_OUTPUT "${OLLAMAX_GO_OUTPUT}" ABSOLUTE)
    set(OLLAMAX_GO_OUTPUT "${OLLAMAX_GO_OUTPUT}" CACHE FILEPATH "Output path for the local Ollamax Go binary")
    get_filename_component(OLLAMAX_GO_OUTPUT_DIR "${OLLAMAX_GO_OUTPUT}" DIRECTORY)

    set(OLLAMAX_GO_LDFLAGS
        "-s -w -X=github.com/ollamax/ollamax/version.Version=${OLLAMAX_VERSION} -X=github.com/ollamax/ollamax/server.mode=release")
    if(OLLAMAX_GO_EXTRA_LDFLAGS)
        string(APPEND OLLAMAX_GO_LDFLAGS " ${OLLAMAX_GO_EXTRA_LDFLAGS}")
    endif()
    if(GO_EXECUTABLE)
        add_custom_target(ollamax-go ALL
            COMMAND ${CMAKE_COMMAND} -E make_directory "${OLLAMAX_GO_OUTPUT_DIR}"
            COMMAND ${CMAKE_COMMAND} -E env CGO_ENABLED=1
                ${GO_EXECUTABLE} build -trimpath -ldflags "${OLLAMAX_GO_LDFLAGS}" -o "${OLLAMAX_GO_OUTPUT}" .
            WORKING_DIRECTORY ${CMAKE_SOURCE_DIR}
            BYPRODUCTS ${OLLAMAX_GO_OUTPUT}
            COMMENT "Building Ollamax Go binary"
            VERBATIM)
    else()
        add_custom_target(ollamax-go ALL
            COMMAND ${CMAKE_COMMAND} -E echo
                "Go executable not found. Install Go or set GO_EXECUTABLE to build the local Ollamax binary."
            COMMAND ${CMAKE_COMMAND} -E false
            COMMENT "Building Ollamax Go binary"
            VERBATIM)
    endif()

    set(_cpu_args)
    if(APPLE AND CMAKE_SYSTEM_PROCESSOR STREQUAL "arm64")
        list(APPEND _cpu_args
            -DBUILD_SHARED_LIBS=OFF
            -DGGML_BACKEND_DL=OFF
            -DGGML_METAL=ON
            -DGGML_METAL_EMBED_LIBRARY=ON)
    else()
        list(APPEND _cpu_args
            -DBUILD_SHARED_LIBS=ON
            -DGGML_BACKEND_DL=ON
            -DGGML_CPU_ALL_VARIANTS=ON)
        if(WIN32)
            list(APPEND _cpu_args -DGGML_OPENMP=ON)
        endif()
        if(APPLE)
            list(APPEND _cpu_args -DGGML_METAL=OFF)
        endif()
    endif()

    ollamax_add_llama_server_build(local
        RUNNER_DIR ""
        TARGETS llama-server llama-quantize
        CMAKE_ARGS ${_cpu_args})

    set(_ollamax_local_deps ollamax-go ollamax-llama-server-local)
    if(OLLAMAX_BINARY_MLX_C_LIBRARY)
        set(_binary_mlx_dir
            "${OLLAMAX_PAYLOAD_INSTALL_PREFIX}/${OLLAMAX_LIB_DIR}/${OLLAMAX_BINARY_MLX_RUNNER_DIR}")
        if(WIN32)
            set(_binary_mlxc_name mlxc.dll)
        else()
            set(_binary_mlxc_name "libmlxc${CMAKE_SHARED_LIBRARY_SUFFIX}")
        endif()
        file(MAKE_DIRECTORY "${_binary_mlx_dir}")
        file(REMOVE "${_binary_mlx_dir}/${_binary_mlxc_name}")
        if(WIN32)
            file(COPY_FILE "${OLLAMAX_BINARY_MLX_C_LIBRARY}"
                "${_binary_mlx_dir}/${_binary_mlxc_name}")
        else()
            file(CREATE_LINK "${OLLAMAX_BINARY_MLX_C_LIBRARY}"
                "${_binary_mlx_dir}/${_binary_mlxc_name}" SYMBOLIC)
        endif()

        if(OLLAMAX_BINARY_XGRAMMAR_LIBRARY)
            add_subdirectory(${CMAKE_SOURCE_DIR}/mlxrunner/xgrammar/native
                ${CMAKE_BINARY_DIR}/binary-xgrammar)
            set_target_properties(ollamax_xgrammar PROPERTIES
                LIBRARY_OUTPUT_DIRECTORY "${_binary_mlx_dir}"
                LIBRARY_OUTPUT_DIRECTORY_DEBUG "${_binary_mlx_dir}"
                LIBRARY_OUTPUT_DIRECTORY_RELEASE "${_binary_mlx_dir}"
                LIBRARY_OUTPUT_DIRECTORY_RELWITHDEBINFO "${_binary_mlx_dir}"
                LIBRARY_OUTPUT_DIRECTORY_MINSIZEREL "${_binary_mlx_dir}"
                RUNTIME_OUTPUT_DIRECTORY "${_binary_mlx_dir}"
                RUNTIME_OUTPUT_DIRECTORY_DEBUG "${_binary_mlx_dir}"
                RUNTIME_OUTPUT_DIRECTORY_RELEASE "${_binary_mlx_dir}"
                RUNTIME_OUTPUT_DIRECTORY_RELWITHDEBINFO "${_binary_mlx_dir}"
                RUNTIME_OUTPUT_DIRECTORY_MINSIZEREL "${_binary_mlx_dir}")
            list(APPEND _ollamax_local_deps ollamax_xgrammar)
        endif()
    endif()

    add_custom_target(ollamax-local ALL
        DEPENDS ${_ollamax_local_deps}
        COMMENT "Building local Ollamax payload")

    install(PROGRAMS "${OLLAMAX_GO_OUTPUT}"
        DESTINATION "${CMAKE_INSTALL_BINDIR}"
        COMPONENT ollamax-local)
endif()

set(_backend_targets)
if(OLLAMAX_HAVE_LLAMA_SERVER)
    foreach(_backend IN LISTS OLLAMAX_LLAMA_BACKENDS)
        if(_backend STREQUAL "cuda_v12")
            ollamax_llama_cuda_preset(${_backend} _cuda_preset)
            set(_cuda_args)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_ARCHITECTURES)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_FLAGS)
            ollamax_append_cuda_toolkit_args(_cuda_args ${_backend})
            ollamax_add_llama_server_build(${_backend}
                PRESET ${_cuda_preset}
                RUNNER_DIR ${_backend}
                TARGETS ggml-cuda
                CMAKE_ARGS ${_cuda_args})
            list(APPEND _backend_targets ollamax-llama-server-${_backend})
        elseif(_backend STREQUAL "cuda_v13")
            ollamax_llama_cuda_preset(${_backend} _cuda_preset)
            set(_cuda_args)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_ARCHITECTURES)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_FLAGS)
            ollamax_append_cuda_toolkit_args(_cuda_args ${_backend})
            ollamax_add_llama_server_build(${_backend}
                PRESET ${_cuda_preset}
                RUNNER_DIR ${_backend}
                TARGETS ggml-cuda
                CMAKE_ARGS ${_cuda_args})
            list(APPEND _backend_targets ollamax-llama-server-${_backend})
        elseif(_backend STREQUAL "rocm_v7_1" OR _backend STREQUAL "rocm_v7_2")
            # ROCm 7.1 and 7.2 currently share build settings. Keep the backend
            # names versioned so future packaging can install side-by-side ROCm
            # payloads without changing the superbuild interface.
            ollamax_rocm_preset(${_backend} _rocm_preset)
            set(_rocm_args
                -DBUILD_SHARED_LIBS=ON
                -DGGML_BACKEND_DL=ON
                -DGGML_HIP=ON
                -DCMAKE_HIP_PLATFORM=amd
                -DOLLAMAX_GPU_BACKEND=hip)
            ollamax_append_cache_arg_if_set(_rocm_args AMDGPU_TARGETS)
            ollamax_append_cache_arg_if_set(_rocm_args CMAKE_HIP_ARCHITECTURES)
            ollamax_append_cache_arg_if_set(_rocm_args CMAKE_HIP_FLAGS)
            ollamax_append_cache_arg_if_set(_rocm_args GGML_CUDA_NO_PEER_COPY)
            ollamax_append_cache_arg_if_set(_rocm_args CMAKE_PREFIX_PATH)
            ollamax_add_llama_server_build(${_backend}
                PRESET ${_rocm_preset}
                RUNNER_DIR ${_backend}
                TARGETS ggml-hip
                CMAKE_ARGS ${_rocm_args})
            list(APPEND _backend_targets ollamax-llama-server-${_backend})
        elseif(_backend STREQUAL "vulkan")
            ollamax_add_llama_server_build(vulkan
                RUNNER_DIR vulkan
                TARGETS ggml-vulkan
                CMAKE_ARGS
                    -DBUILD_SHARED_LIBS=ON
                    -DGGML_BACKEND_DL=ON
                    -DGGML_VULKAN=ON
                    -DOLLAMAX_GPU_BACKEND=vulkan)
            list(APPEND _backend_targets ollamax-llama-server-vulkan)
        elseif(_backend STREQUAL "cuda_jetpack6")
            if(CMAKE_CUDA_ARCHITECTURES)
                set(_cuda_preset llama_cuda_jetpack6_user_arch)
            else()
                set(_cuda_preset llama_cuda_jetpack6)
            endif()
            set(_cuda_args)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_ARCHITECTURES)
            ollamax_append_cache_arg_if_set(_cuda_args CMAKE_CUDA_FLAGS)
            ollamax_add_llama_server_build(${_backend}
                PRESET ${_cuda_preset}
                RUNNER_DIR ${_backend}
                TARGETS ggml-cuda
                CMAKE_ARGS ${_cuda_args})
            list(APPEND _backend_targets ollamax-llama-server-${_backend})
        else()
            message(FATAL_ERROR
                "Unknown OLLAMAX_LLAMA_BACKENDS entry '${_backend}'")
        endif()
    endforeach()
endif()

if(_backend_targets)
    add_custom_target(ollamax-llama-server-backends ALL
        DEPENDS ${_backend_targets}
        COMMENT "Building llama-server GPU backends")
endif()

set(_mlx_targets)
foreach(_backend IN LISTS OLLAMAX_MLX_BACKENDS)
    if(_backend STREQUAL "cuda_v13")
        ollamax_mlx_cuda_preset(_mlx_cuda_preset)
        set(_mlx_cuda_args)
        ollamax_append_cache_arg_if_set(_mlx_cuda_args CMAKE_CUDA_ARCHITECTURES)
        ollamax_append_cache_arg_if_set(_mlx_cuda_args MLX_CUDA_ARCHITECTURES)
        ollamax_append_cache_arg_if_set(_mlx_cuda_args CMAKE_CUDA_FLAGS)
        ollamax_add_mlx_build(cuda_v13
            PRESET ${_mlx_cuda_preset}
            RUNNER_DIR mlx_cuda_v13
            CMAKE_ARGS ${_mlx_cuda_args})
        list(APPEND _mlx_targets ollamax-mlx-cuda_v13)
    elseif(_backend STREQUAL "metal_v3")
        if(NOT APPLE)
            message(FATAL_ERROR "OLLAMAX_MLX_BACKENDS=metal_v3 is only supported on macOS")
        endif()
        ollamax_check_metal_toolchain(_metal_version)
        ollamax_add_mlx_build(metal_v3
            PRESET mlx_metal_v3
            RUNNER_DIR mlx_metal_v3)
        list(APPEND _mlx_targets ollamax-mlx-metal_v3)
    elseif(_backend STREQUAL "metal_v4")
        if(NOT APPLE)
            message(FATAL_ERROR "OLLAMAX_MLX_BACKENDS=metal_v4 is only supported on macOS")
        endif()
        ollamax_check_metal_toolchain(_metal_version)
        ollamax_macos_sdk_major_version(_ollamax_mlx_sdk_major)
        if(_ollamax_mlx_sdk_major
            AND _ollamax_mlx_sdk_major VERSION_GREATER_EQUAL 26.2)
            ollamax_add_mlx_build(metal_v4
                PRESET mlx_metal_v4
                RUNNER_DIR mlx_metal_v4)
            list(APPEND _mlx_targets ollamax-mlx-metal_v4)
        else()
            message(FATAL_ERROR
                "OLLAMAX_MLX_BACKENDS=metal_v4 requires the macOS 26.2 SDK. "
                "Install a newer Xcode or use OLLAMAX_MLX_BACKENDS=metal_v3.")
        endif()
    else()
        message(FATAL_ERROR
            "Unknown OLLAMAX_MLX_BACKENDS entry '${_backend}'")
    endif()
endforeach()

if(_mlx_targets)
    add_custom_target(ollamax-mlx-backends ALL
        DEPENDS ${_mlx_targets}
        COMMENT "Building MLX backends")
endif()

install(DIRECTORY "${OLLAMAX_PAYLOAD_INSTALL_PREFIX}/${OLLAMAX_LIB_DIR}/"
    DESTINATION "${OLLAMAX_LIB_DIR}"
    COMPONENT ollamax-local
    USE_SOURCE_PERMISSIONS)
