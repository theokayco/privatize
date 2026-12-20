// The only place this library names its hosts. Rewritten from platform.json by libraries/tools/sync-hosts.mjs.
import Foundation

public enum PrivatizeHosts {
    public static let defaultBaseURL = URL(string: "https://api.privatize.net")! // sync-hosts:api
    public static let docsURL = URL(string: "https://developer.privatize.net/docs")! // sync-hosts:docs
}
