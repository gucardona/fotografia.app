import "@fontsource-variable/geist";
import "./styles.css";

// A visitor's link (/s/<token>) loads the visitor page alone: no admin screens, no session, no query cache.
const el = document.getElementById("root")!;
void (location.pathname.startsWith("/s/") ? import("./visitor/boot") : import("./app/boot")).then((m) => m.boot(el));
