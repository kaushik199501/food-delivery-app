import { forwardRef, useImperativeHandle, useRef, useState } from "react";
import { StyleSheet, View } from "react-native";
import { WebView, type WebViewMessageEvent } from "react-native-webview";

import { mapHtml } from "@/lib/mapHtml";
import { colors, radius } from "@/lib/theme";

export type MapPinHandle = { moveTo: (lat: number, lng: number) => void };

type Props = {
  lat: number;
  lng: number;
  /** Called when the person stops moving the map; the pin is always the map's centre. */
  onMove: (lat: number, lng: number) => void;
  label: string; // spoken by screen readers
};

/**
 * A small map with a fixed pin in the middle: drag the map to put the pin on
 * your door. Our own ~100 lines of tile code in a WebView, so no map SDK or
 * third-party script is loaded. Tiles come from config.mapTileUrl.
 */
export const MapPin = forwardRef<MapPinHandle, Props>(function MapPin({ lat, lng, onMove, label }, ref) {
  const web = useRef<WebView<object>>(null);
  // Built once: later moves go through moveTo so the map doesn't reload.
  const [html] = useState(() => mapHtml(lat, lng));

  useImperativeHandle(ref, () => ({
    moveTo: (a, b) => web.current?.injectJavaScript(`window.moveTo(${Number(a)}, ${Number(b)}); true;`),
  }));

  function onMessage(e: WebViewMessageEvent) {
    try {
      const m = JSON.parse(e.nativeEvent.data) as { lat: number; lng: number };
      if (Number.isFinite(m.lat) && Number.isFinite(m.lng)) onMove(m.lat, m.lng);
    } catch {
      // not ours
    }
  }

  return (
    <View style={styles.box} accessible accessibilityLabel={label}>
      <WebView<object>
        ref={web}
        source={{ html }}
        originWhitelist={["*"]}
        onMessage={onMessage}
        scrollEnabled={false}
        overScrollMode="never"
        setSupportMultipleWindows={false}
        javaScriptEnabled
        style={styles.web}
      />
    </View>
  );
});

const styles = StyleSheet.create({
  box: { height: 240, borderRadius: radius.md, overflow: "hidden", borderWidth: 1, borderColor: colors.border },
  web: { flex: 1 },
});
