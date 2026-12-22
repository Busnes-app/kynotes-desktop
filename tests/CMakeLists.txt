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

add_test(NAME metadata COMMAND "${CMAKE_CURRENT_SOURCE_DIR}/metadata.sh"
  "${CMAKE_BINARY_DIR}/app/com.kysecurity.notes.desktop" "${CMAKE_BINARY_DIR}/app/com.kysecurity.notes.metainfo.xml" "${PROJECT_VERSION}")
