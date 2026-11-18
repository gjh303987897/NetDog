#if os(iOS) || os(macOS)
import Foundation
import ImageIO
import UniformTypeIdentifiers

func makeImageDecoder() -> any ImageDecoder { HEIFDecoder() }

private final class HEIFDecoder: ImageDecoder {
    func close() {}

    func decodeHEIF(data: Data, maxPixels: Int, maxDimension: Int) throws -> Thumbnail {
        autoreleasepool {
            let empty = Thumbnail(png: Data(), width: 0, height: 0, tooLarge: false)
            guard let source = CGImageSourceCreateWithData(data as CFData, nil),
                  let identifier = CGImageSourceGetType(source),
                  let type = UTType(identifier as String),
                  type.conforms(to: .heif) || type.conforms(to: .heic) else { return empty }
            let index = CGImageSourceGetPrimaryImageIndex(source)
            guard let properties = CGImageSourceCopyPropertiesAtIndex(source, index, nil) as? [String: Any],
                  let width = properties[kCGImagePropertyPixelWidth as String] as? Int, width > 0,
                  let height = properties[kCGImagePropertyPixelHeight as String] as? Int, height > 0 else { return empty }
            if width > maxPixels / height {
                return Thumbnail(png: Data(), width: width, height: height, tooLarge: true)
            }
            let options: [String: Any] = [
                kCGImageSourceCreateThumbnailFromImageAlways as String: true,
                kCGImageSourceCreateThumbnailWithTransform as String: true,
                kCGImageSourceThumbnailMaxPixelSize as String: maxDimension,
                kCGImageSourceShouldCacheImmediately as String: true
            ]
            let png = NSMutableData()
            guard let bitmap = CGImageSourceCreateThumbnailAtIndex(source, index, options as CFDictionary),
                  let output = CGImageDestinationCreateWithData(png as CFMutableData, UTType.png.identifier as CFString, 1, nil)
            else { return empty }
            CGImageDestinationAddImage(output, bitmap, nil)
            guard CGImageDestinationFinalize(output) else { return empty }
            let orientation = properties[kCGImagePropertyOrientation as String] as? Int ?? 1
            let rotated = (5...8).contains(orientation)
            return Thumbnail(png: png as Data, width: rotated ? height : width, height: rotated ? width : height, tooLarge: false)
        }
    }
}
#endif
