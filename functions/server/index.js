// GET /server/?name=: the English server page with the server's own tags and summary in it.
import { serverPage } from "../_lib/server-page.js";

export const onRequest = (context) => serverPage(context, "en");
