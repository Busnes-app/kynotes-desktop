# Builds kynotes-core with the Go toolchain. go build does its own dependency tracking.
find_program(GO_EXECUTABLE go REQUIRED HINTS /usr/lib/sdk/golang/bin)
set(_brand "github.com/Busnes-app/kynotes-desktop/core/internal/brand")
set(_ldflags "-s -w -X ${_brand}.ID=${KY_BRAND} -X ${_brand}.Version=${PROJECT_VERSION}")
if(KY_BRAND STREQUAL "krotri")
  string(APPEND _ldflags " -X ${_brand}.Domain=${KROTRI_DOMAIN}")
endif()
set(KYNOTES_GO_TAGS "")
if(KYNOTES_LOOPBACK)
  set(KYNOTES_GO_TAGS kynotes_loopback)
endif()
set(KYNOTES_CORE "${CMAKE_BINARY_DIR}/bin/kynotes-core" CACHE INTERNAL "")
add_custom_target(kynotes-core ALL
  COMMAND ${CMAKE_COMMAND} -E env CGO_ENABLED=0 "${GO_EXECUTABLE}" build -trimpath -buildvcs=false
    "-tags=${KYNOTES_GO_TAGS}" "-ldflags=${_ldflags}" -o "${KYNOTES_CORE}" ./cmd/kynotes-core
  WORKING_DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}"
  BYPRODUCTS "${KYNOTES_CORE}" VERBATIM)
# Looks at the program itself, before anything is copied: it could come from an earlier test build.
install(CODE "execute_process(COMMAND \"${PROJECT_SOURCE_DIR}/scripts/check-core.sh\" \"${KYNOTES_CORE}\" RESULT_VARIABLE _checked)
if(NOT _checked EQUAL 0)
  message(FATAL_ERROR \"This kynotes-core is not installed\")
endif()" ALL_COMPONENTS)
install(PROGRAMS "${KYNOTES_CORE}" DESTINATION "${CMAKE_INSTALL_BINDIR}")
if(BUILD_TESTING)
  add_test(NAME core COMMAND "${GO_EXECUTABLE}" test -timeout 3m ./... WORKING_DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}")
  # The client accepts what a test build has to, and the engine's tests talk to a fake server on 127.0.0.1, which only this tag allows.
  add_test(NAME core-loopback COMMAND "${GO_EXECUTABLE}" test -timeout 3m -tags kynotes_loopback ./internal/api ./internal/engine ./cmd/... ./internal/realserver WORKING_DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}")
  if(NOT KYNOTES_LOOPBACK) # a test build cannot be installed
    add_test(NAME core-build-tags COMMAND "${PROJECT_SOURCE_DIR}/scripts/check-core.sh" "${KYNOTES_CORE}")
  endif()
endif()
