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
install(PROGRAMS "${KYNOTES_CORE}" DESTINATION "${CMAKE_INSTALL_BINDIR}")
if(BUILD_TESTING)
  add_test(NAME core COMMAND "${GO_EXECUTABLE}" test -timeout 3m ./... WORKING_DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}")
  # The engine's tests talk to a fake server on 127.0.0.1, which only this tag allows.
  add_test(NAME core-loopback COMMAND "${GO_EXECUTABLE}" test -timeout 3m -tags kynotes_loopback ./internal/engine ./cmd/... ./internal/realserver WORKING_DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}")
  # The program that gets installed says itself which tags it was built with.
  add_test(NAME core-build-tags COMMAND "${GO_EXECUTABLE}" version -m "${KYNOTES_CORE}")
  if(KYNOTES_LOOPBACK) # shows that the check would notice the tag
    set_tests_properties(core-build-tags PROPERTIES PASS_REGULAR_EXPRESSION "-tags=kynotes_loopback")
  else()
    set_tests_properties(core-build-tags PROPERTIES FAIL_REGULAR_EXPRESSION "kynotes_loopback")
  endif()
endif()
