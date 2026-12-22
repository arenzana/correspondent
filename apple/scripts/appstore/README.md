# App Store screenshots

Captured from the Simulator and the Mac app against an invented demo server
(every feed, article and picture is made up), then framed with a headline at
the App Store's native sizes: iPhone 6.9" 1320x2868, iPad 13" 2064x2752, Mac
1440x900 (2880x1800 on a Retina display). sRGB, no alpha.

1. Start the demo server and leave it running:

       cd ui && SHOTS_PORT=8399 node scripts/screenshots.mjs --serve /tmp/serve.json

2. Build Debug for the Simulator and for macOS (the `CORR_*` launch settings
   exist only in Debug), and make an iPhone 17 Pro Max and an iPad Pro 13"
   simulator.

3. Capture:

       APP=<dd>/Build/Products/Debug-iphonesimulator/Correspondent.app \
         apple/scripts/appstore/capture.sh /tmp/serve.json <iphone udid> raw/iphone phone
       APP=... apple/scripts/appstore/capture.sh /tmp/serve.json <ipad udid> raw/ipad ipad
       APP=<dd>/Build/Products/Debug/Correspondent.app \
         apple/scripts/appstore/capture-mac.sh /tmp/serve.json raw/mac

4. Frame (headlines are in `frame.mjs`):

       node apple/scripts/appstore/frame.mjs raw framed

5. Check: `sips -g pixelWidth -g pixelHeight -g hasAlpha framed/*.png`.

Uploading goes through the App Store Connect API (display types
`APP_IPHONE_67`, `APP_IPAD_PRO_3GEN_129`, `APP_DESKTOP`).
