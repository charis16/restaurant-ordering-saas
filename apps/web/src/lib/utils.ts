import { createCn } from "cn/config";

/**
 * The project's `cn`: the `cn` engine extended with the custom scales declared
 * in `globals.css`, which its default tables cannot classify.
 *
 * Without this, `text-label-md` (a font *size*) collides with a variant's
 * `text-primary-foreground` (a font *color*) and silently drops it, so a filled
 * button rendered its label in the inherited dark ink on iOS blue. The
 * `gutter-*` / `section` / `page-margin` spacing steps have the mirror problem:
 * as unknown values they never supersede a primitive's own `px-2.5`, leaving the
 * winner to stylesheet order.
 */
export const cn = createCn({
  extend: {
    theme: {
      spacing: [
        "gutter-xs",
        "gutter-sm",
        "gutter-md",
        "gutter-lg",
        "gutter-xl",
        "section",
        "page-margin",
      ],
    },
    classGroups: {
      "font-size": [
        {
          text: [
            "display-lg",
            "display-lg-mobile",
            "headline-lg",
            "headline-md",
            "title-md",
            "body-lg",
            "body-md",
            "body-sm",
            "label-lg",
            "label-md",
            "label-sm",
          ],
        },
      ],
    },
  },
});
