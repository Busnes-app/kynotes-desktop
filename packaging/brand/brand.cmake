# Display names. ky.json and krotri.json are ky-ui's src/brand.json and src/brand-krotri.json,
# copied unchanged; copy them again when ky-ui changes. IDs never come from here.
file(READ "${CMAKE_CURRENT_LIST_DIR}/${KY_BRAND}.json" _brand)
string(JSON KY_NAME GET "${_brand}" products kynotes name)
string(JSON KY_LAUNCHER GET "${_brand}" products kynotes launcherLabel)
string(JSON KY_OPERATOR_LINE GET "${_brand}" strings operatorLine)
if(KY_BRAND STREQUAL "krotri")
  string(JSON KY_EULA_URL GET "${_brand}" legal eula)
  string(JSON KY_PRIVACY_URL GET "${_brand}" legal privacy)
  string(JSON KY_DEVELOPER GET "${_brand}" operator)
  string(JSON KY_ACCOUNT GET "${_brand}" products kyidentity name)
  set(KY_HOMEPAGE "https://krotri.com")
else()
  set(KY_EULA_URL "") # the ky brand has no EULA page
  set(KY_PRIVACY_URL "https://busnes.app/privacy.html")
  set(KY_DEVELOPER "Ky Technologies")
  set(KY_ACCOUNT "")
  set(KY_HOMEPAGE "https://busnes.app")
endif()
