// A host app of an NSGo framework's widgets. Built with the framework, it shows the app too, whose widget.Update writes the timelines.
import AppIntents
import NSGoWidgetKit
import UIKit
#if canImport(Widgets)
import Widgets
#endif

@available(iOS 17.0, *)
struct HostIntents: AppIntentsPackage {
    static var includedPackages: [any AppIntentsPackage.Type] { [NSGoWidgetIntents.self] }
}

final class SceneDelegate: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?

    func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options: UIScene.ConnectionOptions) {
        guard let scene = scene as? UIWindowScene else { return }
        let controller = UIViewController()
        controller.view.backgroundColor = .systemBackground
        #if canImport(Widgets)
        let view = NSGoView(frame: controller.view.bounds)
        view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        controller.view.addSubview(view)
        #endif
        window = UIWindow(windowScene: scene)
        window?.rootViewController = controller
        window?.makeKeyAndVisible()
    }
}

final class AppDelegate: UIResponder, UIApplicationDelegate {
    func application(_ app: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
        #if canImport(Widgets)
        // Here rather than with the scene: iOS starts the app without one for a widget's button.
        NSGoStart()
        #endif
        return true
    }

    func application(_ app: UIApplication, configurationForConnecting session: UISceneSession, options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let configuration = UISceneConfiguration(name: nil, sessionRole: session.role)
        configuration.delegateClass = SceneDelegate.self
        return configuration
    }
}

UIApplicationMain(CommandLine.argc, CommandLine.unsafeArgv, nil, NSStringFromClass(AppDelegate.self))
