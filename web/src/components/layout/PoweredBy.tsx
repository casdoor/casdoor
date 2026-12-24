import * as Conf from "@/Conf";
import {useIsDark} from "@/hooks/use-theme";
import * as Setting from "@/lib/setting";

/**
 * Keeps an element of the default footer visible against the custom CSS of an application when the license does not
 * allow a footer of its own: an inline !important wins over any stylesheet.
 */
export function pinVisible(display: string) {
  return (element: HTMLElement | null) => {
    if (element && !Conf.AllowCustomFooter) {
      element.style.setProperty("display", display, "important");
      element.style.setProperty("visibility", "visible", "important");
      element.style.setProperty("opacity", "1", "important");
    }
  };
}

/**
 * The default footer: "Powered by" followed by the Casdoor wordmark, which has a
 * light and a dark variant. The antd frontend renders the same image rather than
 * the word "Casdoor", and a deployment can replace the whole line through
 * `Conf.CustomFooter` or, with a license that allows it, an application's `footerHtml`. `dark` is for a footer
 * on a dark backdrop while the page itself is light.
 */
export function PoweredBy({dark = false}: {dark?: boolean}) {
  const isDark = useIsDark() || dark;

  if (Conf.CustomFooter !== null) {
    return <>{Conf.CustomFooter}</>;
  }

  return (
    <span ref={pinVisible("inline-flex")} className="inline-flex items-center gap-1">
      Powered by
      <a ref={pinVisible("inline")} href="https://casdoor.org" target="_blank" rel="noreferrer">
        <img
          ref={pinVisible("inline")}
          src={Setting.getLogo([isDark ? "dark" : "light"])}
          alt="Casdoor"
          height={20}
          className="h-5 w-auto pb-[3px]"
        />
      </a>
    </span>
  );
}
