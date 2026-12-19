import SwiftUI
import CorrespondentKit

/// Sign in to a Correspondent server, as the web's login page. The password
/// (or an access code an admin made, behind a quiet link) is exchanged for a
/// token for this device and never kept.
struct SignInView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.theme) private var theme
    @Environment(\.openURL) private var openURL
    /// The main server is filled in; people running their own change it.
    @State private var server = SignInView.defaultServer
    @State private var username = ""
    @State private var password = ""
    @State private var useCode = false
    @State private var code = ""
    @State private var busy = false
    @State private var message = ""

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                HStack(spacing: 12) {
                    Mark(size: 40)
                    Text("Correspondent").font(Typeface.read.font(30, weight: 560, opsz: 48)).foregroundStyle(theme.ink)
                }
                .padding(.bottom, 8)
                Text("Sign in to your Correspondent server.").font(Typeface.ui.font(16)).foregroundStyle(theme.slate)

                field("Server", text: $server, prompt: "rss.example.org")
                    .textContentType(.URL)
                    #if os(iOS)
                    .keyboardType(.URL).textInputAutocapitalization(.never)
                    #endif
                field("Username", text: $username, prompt: "")
                    .textContentType(.username)
                    #if os(iOS)
                    .textInputAutocapitalization(.never)
                    #endif
                if useCode {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Access code").font(Typeface.ui.font(13.5, weight: 600)).foregroundStyle(theme.ink)
                        // Visible as typed: a long code is easier to check than to type blind.
                        TextField("", text: $code)
                            .accessibilityLabel("Access code")
                            .textContentType(.oneTimeCode)
                            .autocorrectionDisabled()
                            #if os(iOS)
                            .textInputAutocapitalization(.never)
                            #endif
                            .font(.system(size: 15, design: .monospaced))
                            .modifier(FieldStyle())
                            .onSubmit(submit)
                    }
                } else {
                    VStack(alignment: .leading, spacing: 6) {
                        Text("Password").font(Typeface.ui.font(13.5, weight: 600)).foregroundStyle(theme.ink)
                        SecureField("", text: $password)
                            .accessibilityLabel("Password")
                            .textContentType(.password)
                            .modifier(FieldStyle())
                            .onSubmit(submit)
                    }
                }

                Button(action: submit) {
                    Text(busy ? "Signing in…" : "Sign in").font(Typeface.ui.font(16, weight: 600)).foregroundStyle(.white)
                        .frame(maxWidth: .infinity).frame(height: 44)
                        .background(RoundedRectangle(cornerRadius: 6).fill(theme.accent))
                }
                .buttonStyle(.plain)
                .disabled(busy || server.isEmpty || username.isEmpty || (useCode ? code : password).isEmpty)

                HStack {
                    Button(useCode ? "Use your password" : "Use an access code") {
                        useCode.toggle()
                        message = ""
                    }
                    Spacer()
                    Button("Privacy") {
                        openURL(Client.privacyURL(Client.serverURL(server) ?? Client.serverURL(Self.defaultServer)!))
                    }
                }
                .font(Typeface.ui.font(13.5))
                .foregroundStyle(theme.slate)
                .buttonStyle(.plain)

                if !message.isEmpty {
                    Text(message).font(Typeface.ui.font(14)).foregroundStyle(theme.danger)
                }
                Text(useCode
                     ? "An access code is made by the server's admin, for one account. Revoking it signs this device out."
                     : "Your password is used once, to get a token for this device. You can revoke it in Settings → Account on the web.")
                    .font(Typeface.ui.font(13)).foregroundStyle(theme.slate)
            }
            .frame(maxWidth: 420)
            .padding(28)
            .frame(maxWidth: .infinity)
            .padding(.top, 60)
        }
        .background(theme.fog)
    }

    static let defaultServer = "rss.arenzana.org"

    private func field(_ label: String, text: Binding<String>, prompt: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label).font(Typeface.ui.font(13.5, weight: 600)).foregroundStyle(theme.ink)
            TextField(prompt, text: text).autocorrectionDisabled().modifier(FieldStyle())
                .accessibilityLabel(label) // the visible label above isn't tied to the field
        }
    }

    private func submit() {
        guard !busy else { return }
        busy = true
        message = ""
        Task {
            do {
                try await app.signIn(server: server, username: username, password: password, code: useCode ? code : nil)
            } catch {
                message = error.localizedDescription
            }
            busy = false
        }
    }
}

struct FieldStyle: ViewModifier {
    @Environment(\.theme) private var theme
    func body(content: Content) -> some View {
        content
            .font(Typeface.ui.font(16))
            .foregroundStyle(theme.ink)
            .textFieldStyle(.plain)
            .padding(.horizontal, 12).frame(height: 42)
            .background(RoundedRectangle(cornerRadius: 6).fill(theme.sheet))
            .overlay(RoundedRectangle(cornerRadius: 6).stroke(theme.rule))
    }
}
