# The real window over the demo, drawn off screen. Needs no display, server or Secret Service.
qt_add_executable(window_test window_test.cpp)
set_target_properties(window_test PROPERTIES RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin" QT_QML_MODULE_NO_IMPORT_SCAN TRUE)
target_link_libraries(window_test PRIVATE kynotesapp kynotesappplugin Qt6::Test)
if(KY_BRAND STREQUAL "krotri")
  target_compile_definitions(window_test PRIVATE KY_KROTRI)
endif()
add_dependencies(window_test kynotes-core)
add_test(NAME window COMMAND window_test)
set_tests_properties(window PROPERTIES TIMEOUT 240 ENVIRONMENT "QT_QPA_PLATFORM=offscreen;QT_QUICK_BACKEND=software;QT_FORCE_STDERR_LOGGING=1")

# The same window over a core of the test's own: one account after another, and answers that come late.
qt_add_executable(accounts_test accounts_test.cpp)
qt_add_executable(fake_core fake_core.cpp)
set_target_properties(accounts_test PROPERTIES RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/fake" QT_QML_MODULE_NO_IMPORT_SCAN TRUE)
set_target_properties(fake_core PROPERTIES RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/fake" OUTPUT_NAME kynotes-core)
target_link_libraries(accounts_test PRIVATE kynotesapp kynotesappplugin Qt6::Test)
target_link_libraries(fake_core PRIVATE Qt6::Gui)
add_dependencies(accounts_test fake_core)
add_test(NAME accounts COMMAND accounts_test)
set_tests_properties(accounts PROPERTIES TIMEOUT 120 ENVIRONMENT "QT_QPA_PLATFORM=offscreen;QT_QUICK_BACKEND=software;QT_FORCE_STDERR_LOGGING=1")

add_test(NAME metadata COMMAND "${CMAKE_CURRENT_SOURCE_DIR}/metadata.sh"
  "${CMAKE_BINARY_DIR}/app/com.kysecurity.notes.desktop" "${CMAKE_BINARY_DIR}/app/com.kysecurity.notes.metainfo.xml" "${PROJECT_VERSION}")

# The switch for plain HTTP cannot be turned on in a Krotri build.
add_test(NAME no-loopback-in-krotri COMMAND "${CMAKE_COMMAND}" -S "${PROJECT_SOURCE_DIR}" -B "${CMAKE_CURRENT_BINARY_DIR}/refused" -DKY_BRAND=krotri -DCMAKE_BUILD_TYPE=Debug -DKYNOTES_LOOPBACK=ON)
set_tests_properties(no-loopback-in-krotri PROPERTIES PASS_REGULAR_EXPRESSION "KYNOTES_LOOPBACK is not available in a krotri build")

# Nor in anything that can be installed; a test build works, and cannot be installed.
add_test(NAME loopback-only-in-tests COMMAND "${CMAKE_COMMAND}" "-DSOURCE=${PROJECT_SOURCE_DIR}" "-DWORK=${CMAKE_CURRENT_BINARY_DIR}/loopback" -P "${CMAKE_CURRENT_SOURCE_DIR}/loopback.cmake")
set_tests_properties(loopback-only-in-tests PROPERTIES TIMEOUT 300)
