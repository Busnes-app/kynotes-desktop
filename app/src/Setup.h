#pragma once

class QQmlEngine;

// What the app and its window test share: names, fonts, style, image providers, i18n.
void setUpApplication();
void setUpEngine(QQmlEngine *engine);
