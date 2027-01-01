import React, { useRef, type ComponentType } from 'react';
import { Linking, View } from 'react-native';
import { CameraView, useCameraPermissions } from 'expo-camera';
import { t } from '@binas/languages';
import { Button, Card, Note, P, round } from '@binas/ui-mobile';

/** Looks for a QR code. No picture is taken or kept. */
function Looking({ onCode }: { onCode: (text: string) => void }) {
  const [may, ask] = useCameraPermissions();
  const last = useRef('');
  if (!may) return <P center>{t('One moment')}</P>;
  if (!may.granted) return (
    <Card style={{ gap: 14 }}>
      <Note>{t('The app needs the camera to read a QR code. It takes no picture.')}</Note>
      <Button icon="scan-line" label={t('Allow the camera')} onPress={() => void (may.canAskAgain ? ask() : Linking.openSettings())} />
    </Card>
  );
  return (
    <View style={{ borderRadius: round.card, overflow: 'hidden', aspectRatio: 1 }} accessibilityLabel={t('Camera')}>
      <CameraView style={{ flex: 1 }} facing="back" barcodeScannerSettings={{ barcodeTypes: ['qr'] }} onBarcodeScanned={({ data }) => { if (data === last.current) return; last.current = data; onCode(data); }} />
    </View>
  );
}
export const Camera: ComponentType<{ onCode: (text: string) => void }> | null = Looking;
