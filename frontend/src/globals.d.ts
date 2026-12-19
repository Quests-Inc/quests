// Hooks the native shells (Android HubActivity) call into the page.
interface Window {
  QuestsAndroid?: {
    openSettings(): void
    saveDataUrl?(dataUrl: string, filename: string, mimeType: string): void
    saveApiToken?(token: string): void
    getDeviceId?(): string
    getDeviceName?(): string
  }
  questsNav?: {
    setTab: (name: string) => void
    currentTab: () => string
  }
}

// no bundled types
declare module 'qrcode'
