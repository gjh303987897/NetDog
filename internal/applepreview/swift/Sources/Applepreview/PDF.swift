#if os(iOS)
import PDFKit
import UIKit

@MainActor func makeDocumentView() -> any DocumentView {
    PDFPreview(frame: .zero)
}

@MainActor private final class PDFPreview: UIView, DocumentView, PDFViewDelegate {
    private let pdf = PDFView()
    private let status = UILabel()
    private var loadingTask: Task<Void, Never>?

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = .systemBackground
        pdf.backgroundColor = .secondarySystemBackground
        pdf.delegate = self
        pdf.displayMode = .singlePageContinuous
        pdf.autoScales = true
        pdf.isHidden = true
        addSubview(pdf)
        status.font = .preferredFont(forTextStyle: .footnote)
        status.adjustsFontForContentSizeCategory = true
        status.textColor = .secondaryLabel
        status.textAlignment = .center
        status.numberOfLines = 0
        addSubview(status)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }

    override func layoutSubviews() {
        super.layoutSubviews()
        pdf.frame = bounds
        status.frame = bounds.insetBy(dx: 16, dy: 12)
    }

    func load(data: Data, loading: String, invalid: String, locked: String) {
        loadingTask?.cancel()
        pdf.document = nil
        pdf.isHidden = true
        status.isHidden = false
        status.text = loading
        // The bridge lends Go's buffer for the call. The document needs owned bytes.
        let contents = data.withUnsafeBytes { Data($0) }
        loadingTask = Task { [weak self] in
            guard !Task.isCancelled else { return }
            let document = await Task.detached(priority: .userInitiated) {
                PDFDocument(data: contents)
            }.value
            guard let self, !Task.isCancelled else { return }
            self.loadingTask = nil
            guard let document else {
                self.status.text = invalid
                return
            }
            guard !document.isLocked else {
                self.status.text = locked
                return
            }
            guard document.pageCount > 0 else {
                self.status.text = invalid
                return
            }
            self.pdf.document = document
            self.pdf.autoScales = true
            self.pdf.isHidden = false
            self.status.isHidden = true
        }
    }

    // Keep external URLs inside the document from opening another app.
    func pdfViewWillClick(onLink sender: PDFView, with url: URL) {}

    nonisolated func close() {
        MainActor.assumeIsolated {
            loadingTask?.cancel()
            loadingTask = nil
            pdf.document = nil
        }
    }
}
#elseif os(macOS)
@MainActor func makeDocumentView() throws -> any DocumentView {
    throw NativeError.unsupported
}
#endif
