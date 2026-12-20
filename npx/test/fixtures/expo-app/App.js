import appsFlyer from "react-native-appsflyer";
import analytics from "@react-native-firebase/analytics";

const DOCS = "https://docs.expo.dev/guides/";

export default function App() {
  appsFlyer.initSdk({ devKey: "test", appId: "id000000000" });
  analytics().logEvent("app_open");
  return null;
}
