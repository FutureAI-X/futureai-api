declare interface WebImage {
  src: string
  fallback?: string
  width?: number
  height?: number
}

declare const __DOC_IMAGES__: Record<string, WebImage>
declare const __HOME_IMAGES__: Record<string, WebImage>
declare const __LOGOS__: { src: string; views: Record<string, string> }
