import clsx from "clsx";
import Image from "next/image";

/** The xosting.net app mark (rounded square), as on every xosting.net site. */
export function Logo({ className, priority }: { className?: string; priority?: boolean }) {
  return <Image src="/brand/logo-mark.png" alt="xosting.net" width={460} height={465} priority={priority} sizes="96px" className={clsx("rounded-[22%]", className)} />;
}

/**
 * The full xosting.net logo. The "xosting" word is white in the file: inverted
 * with the hue kept it reads dark on the light theme, as on xosting.net.
 * `onDark` keeps the original colours on a dark background in either theme.
 */
export function Wordmark({ className, priority, onDark }: { className?: string; priority?: boolean; onDark?: boolean }) {
  return (
    <Image
      src="/brand/logo-full.png"
      alt="xosting.net"
      width={600}
      height={130}
      priority={priority}
      sizes="200px"
      className={clsx("h-7 w-auto", !onDark && "light:hue-rotate-180 light:invert", className)}
    />
  );
}
