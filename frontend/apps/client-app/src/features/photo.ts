import { Platform } from 'react-native';
import * as ImagePicker from 'expo-image-picker';

export type Photo = { name: string; content: string };
const MOST = 4_000_000; // letters in base64, as the agreement allows

/** Takes one picture with the camera. It goes straight to the server and never into the gallery of the phone. */
export async function takePhoto(name: string, face = false): Promise<Photo | 'no' | 'denied' | 'large'> {
  const wish: ImagePicker.ImagePickerOptions = { mediaTypes: ['images'], quality: 0.5, base64: true, exif: false, cameraType: face ? ImagePicker.CameraType.front : ImagePicker.CameraType.back };
  // A browser has no camera here, so it asks for a file.
  if (Platform.OS !== 'web' && !(await ImagePicker.requestCameraPermissionsAsync()).granted) return 'denied';
  const got = Platform.OS === 'web' ? await ImagePicker.launchImageLibraryAsync(wish) : await ImagePicker.launchCameraAsync(wish);
  const content = got.canceled ? undefined : got.assets[0]?.base64;
  if (!content) return 'no';
  return content.length > MOST ? 'large' : { name: `${name}.jpg`, content };
}
