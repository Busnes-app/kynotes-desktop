cmake_minimum_required(VERSION 3.24)
# The one place the version is written. Keep the metainfo release list in step (ctest metadata).
project(KyNotesDesktop VERSION 0.1.0 LANGUAGES CXX)
set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)

if(NOT CMAKE_BUILD_TYPE)
  set(CMAKE_BUILD_TYPE RelWithDebInfo CACHE STRING "Build type" FORCE)
endif()

# ky (KyNotes, any self-hosted server) or krotri (Krotri Notes, Krotri's own servers).
set(KY_BRAND "ky" CACHE STRING "Brand: ky or krotri")
set_property(CACHE KY_BRAND PROPERTY STRINGS ky krotri)
if(NOT KY_BRAND MATCHES "^(ky|krotri)$")
  message(FATAL_ERROR "KY_BRAND must be ky or krotri, not '${KY_BRAND}'")
endif()
# The hosted domain of a krotri build; staging.krotri.app is for tests.
set(KROTRI_DOMAIN "krotri.app" CACHE STRING "krotri.app or staging.krotri.app")
if(NOT KROTRI_DOMAIN MATCHES "^(staging\\.)?krotri\\.app$")
  message(FATAL_ERROR "KROTRI_DOMAIN must be krotri.app or staging.krotri.app")
endif()
# Lets the core talk to http://127.0.0.1 for tests. Never in a krotri build, nor in one that is made to be
# installed; core/CMakeLists.txt also refuses to install such a core, whatever the build type.
option(KYNOTES_LOOPBACK "Accept a plain HTTP server on this machine (tests only)" OFF)
if(KYNOTES_LOOPBACK AND KY_BRAND STREQUAL "krotri")
  message(FATAL_ERROR "KYNOTES_LOOPBACK is not available in a krotri build")
endif()
if(KYNOTES_LOOPBACK)
  string(TOLOWER "${CMAKE_BUILD_TYPE}" _type)
  if(NOT _type STREQUAL "debug" OR CMAKE_CONFIGURATION_TYPES OR CMAKE_INSTALL_PREFIX MATCHES "^/app(/|$)"
      OR DEFINED ENV{FLATPAK_DEST} OR DEFINED ENV{FLATPAK_BUILDER_BUILDDIR})
    message(FATAL_ERROR "KYNOTES_LOOPBACK is for test builds only: it needs -DCMAKE_BUILD_TYPE=Debug and is never part of a Flatpak")
  endif()
endif()

add_compile_options(-Wall -Wextra -Wshadow -Wnon-virtual-dtor -Woverloaded-virtual -fstack-protector-strong -fno-common)
add_compile_definitions(_GLIBCXX_ASSERTIONS QT_NO_CAST_FROM_ASCII QT_NO_CAST_TO_ASCII
  $<$<OR:$<CONFIG:Release>,$<CONFIG:RelWithDebInfo>,$<CONFIG:MinSizeRel>>:_FORTIFY_SOURCE=3>)
add_link_options(-Wl,-z,relro -Wl,-z,now -Wl,-z,noexecstack)
set(CMAKE_POSITION_INDEPENDENT_CODE ON)

find_package(Qt6 6.8 REQUIRED COMPONENTS Core Gui Qml Quick QuickControls2 Svg Test)
find_package(KF6Kirigami REQUIRED)
find_package(KF6I18n REQUIRED)
find_package(KF6DBusAddons REQUIRED)
qt_standard_project_setup(REQUIRES 6.8)

include(GNUInstallDirs)
include(CTest)
include(packaging/brand/brand.cmake)
add_subdirectory(core)
add_subdirectory(app)
if(BUILD_TESTING)
  add_subdirectory(tests)
endif()
