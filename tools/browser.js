'use strict';

// Starts Chromium for the tests that drive a running WRM. It takes the installed playwright, or
// the pinned playwright-core of tools/wiki (npm ci --prefix tools/wiki) with the browser that
// CHROMIUM_PATH names, which is how CI runs them.
function playwright() {
  for (const name of ['playwright', 'playwright-core', './wiki/node_modules/playwright-core']) {
    try { return require(name); } catch (e) { if (e.code !== 'MODULE_NOT_FOUND') throw e; }
  }
  throw new Error('playwright is not installed: npm ci --prefix tools/wiki --ignore-scripts, and set CHROMIUM_PATH');
}

exports.launch = () => playwright().chromium.launch(process.env.CHROMIUM_PATH ? {executablePath: process.env.CHROMIUM_PATH} : {});
