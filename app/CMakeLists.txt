configure_file(src/Brand.h.in Brand.h @ONLY)

# A library, so that the window test runs the same window.
qt_add_library(kynotesapp STATIC)
file(GLOB _qml RELATIVE "${CMAKE_CURRENT_SOURCE_DIR}" CONFIGURE_DEPENDS qml/*.qml)
foreach(_file IN LISTS _qml)
  get_filename_component(_alias "${_file}" NAME)
  set_source_files_properties("${_file}" PROPERTIES QT_RESOURCE_ALIAS "${_alias}")
endforeach()
qt_add_qml_module(kynotesapp
  URI com.kysecurity.notes
  VERSION 1.0
  OUTPUT_DIRECTORY "${CMAKE_CURRENT_BINARY_DIR}/qml/com/kysecurity/notes"
  QML_FILES ${_qml}
  SOURCES
    src/BlockModel.cpp src/BlockModel.h
    src/Core.cpp src/Core.h
    src/InkItem.cpp src/InkItem.h
    src/InputHold.cpp src/InputHold.h
    src/SpanHighlighter.cpp src/SpanHighlighter.h
    src/Theme.cpp src/Theme.h)
target_sources(kynotesapp PRIVATE src/Images.cpp src/Images.h src/Setup.cpp src/Setup.h)
target_include_directories(kynotesapp PUBLIC src "${CMAKE_CURRENT_BINARY_DIR}")
target_link_libraries(kynotesapp PUBLIC Qt6::Quick Qt6::QuickControls2 Qt6::Svg KF6::Kirigami KF6::I18n KF6::I18nQml)

file(GLOB _icons RELATIVE "${CMAKE_CURRENT_SOURCE_DIR}" CONFIGURE_DEPENDS icons/*.svg)
qt_add_resources(kynotesapp icons PREFIX / FILES ${_icons} fonts/SpaceGrotesk-VariableFont_wght.ttf)
set_source_files_properties("artwork/${KY_BRAND}/256.png" PROPERTIES QT_RESOURCE_ALIAS app.png)
qt_add_resources(kynotesapp artwork PREFIX /artwork FILES "artwork/${KY_BRAND}/256.png")

qt_add_executable(kynotes src/main.cpp)
# Kirigami's plugins load at run time; the scan would only look for static ones.
set_target_properties(kynotes PROPERTIES RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/bin" QT_QML_MODULE_NO_IMPORT_SCAN TRUE)
target_link_libraries(kynotes PRIVATE kynotesapp kynotesappplugin KF6::DBusAddons)
add_dependencies(kynotes kynotes-core)
install(TARGETS kynotes RUNTIME DESTINATION "${CMAKE_INSTALL_BINDIR}")

set(_id com.kysecurity.notes)
configure_file("${PROJECT_SOURCE_DIR}/packaging/${_id}.desktop.in" "${_id}.desktop" @ONLY)
configure_file("${PROJECT_SOURCE_DIR}/packaging/${_id}.metainfo.xml.in" "${_id}.metainfo.xml" @ONLY)
configure_file("${PROJECT_SOURCE_DIR}/packaging/${_id}.service.in" "${_id}.service" @ONLY)
install(FILES "${CMAKE_CURRENT_BINARY_DIR}/${_id}.desktop" DESTINATION "${CMAKE_INSTALL_DATADIR}/applications")
install(FILES "${CMAKE_CURRENT_BINARY_DIR}/${_id}.metainfo.xml" DESTINATION "${CMAKE_INSTALL_DATADIR}/metainfo")
install(FILES "${CMAKE_CURRENT_BINARY_DIR}/${_id}.service" DESTINATION "${CMAKE_INSTALL_DATADIR}/dbus-1/services")
foreach(_size 48 64 128 256 512)
  install(FILES "artwork/${KY_BRAND}/${_size}.png" DESTINATION "${CMAKE_INSTALL_DATADIR}/icons/hicolor/${_size}x${_size}/apps" RENAME "${_id}.png")
endforeach()
install(FILES "${PROJECT_SOURCE_DIR}/LICENSE" fonts/OFL.txt icons/LICENSE.md DESTINATION "${CMAKE_INSTALL_DATADIR}/licenses/${_id}")
