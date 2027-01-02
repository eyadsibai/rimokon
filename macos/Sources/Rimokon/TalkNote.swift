import SwiftUI

/// How talking to the TV goes (#188). It's over the touchpad and whatever else is there, which nobody needs then, so that
/// no key moves. A click goes to what's under it.
struct TalkNote: View {
    let talk: RemoteSession.Talk

    private var held: Bool { talk == .waiting || talk == .listening }
    private var failed: Bool {
        if case .failed = talk { return true }
        return false
    }

    var body: some View {
        // Without room for the picture there's the text alone, and that in small letters before it's cut off
        ViewThatFits(in: .vertical) {
            VStack(spacing: 8) {
                Image(systemName: held ? "mic.fill" : "mic.slash.fill")
                    .font(.system(size: 32))
                    .foregroundStyle(talk == .listening ? Color.accentColor : Color.secondary)
                text(.callout)
            }
            text(.callout)
            text(.caption)
        }
        .padding(8)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
        .background(.background, in: RoundedRectangle(cornerRadius: 10))
        .overlay {
            RoundedRectangle(cornerRadius: 10)
                .strokeBorder(talk == .listening ? Color.accentColor : Color.primary.opacity(0.12), lineWidth: talk == .listening ? 2 : 1)
        }
        .allowsHitTesting(false)
    }

    private func text(_ font: Font) -> some View {
        Text(talk.text).font(font).multilineTextAlignment(.center)
            .foregroundStyle(failed ? Color.red : Color.primary)
    }
}
