import React, { useEffect, useRef, type MutableRefObject } from 'react';
import { Linking } from 'react-native';
import { WebView } from 'react-native-webview';
import { originOf, type Told } from './say';

export type Props = { address: string; origin: string; name: string; onSay: (text: unknown) => void; tell: MutableRefObject<((x: Told) => void) | undefined> };

/** The page of a company. It keeps nothing on the phone, reads no files, and does not hear which phone this is. */
export function Frame({ address, origin, name, onSay, tell }: Props) {
  const view = useRef<WebView<object>>(null);
  useEffect(() => {
    tell.current = (x) => view.current?.injectJavaScript(`window.dispatchEvent(new MessageEvent('message', { data: ${JSON.stringify(JSON.stringify(x))} })); true;`);
    return () => { tell.current = undefined; };
  }, [tell]);
  return (
    <WebView<object>
      ref={view} source={{ uri: address }} accessibilityLabel={name} style={{ flex: 1 }} userAgent="Mozilla/5.0 (Mobile) BinasCore/1"
      originWhitelist={['https://*']} incognito cacheEnabled={false} sharedCookiesEnabled={false} thirdPartyCookiesEnabled={false} allowFileAccess={false} geolocationEnabled={false}
      setSupportMultipleWindows={false} mixedContentMode="never" webviewDebuggingEnabled={false} allowsBackForwardNavigationGestures={false}
      onMessage={(e) => { if (originOf(e.nativeEvent.url) === origin) onSay(e.nativeEvent.data); }}
      onShouldStartLoadWithRequest={(r) => {
        if (r.isTopFrame === false || originOf(r.url) === origin) return true;
        if (/^(https|tel|mailto):/.test(r.url)) void Linking.openURL(r.url).catch(() => undefined); // another company, so another app
        return false;
      }}
    />
  );
}
