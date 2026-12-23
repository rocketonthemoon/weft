import Link from "next/link";
import "./globals.css";
export const metadata = { title: "Harbor" };
export default function Layout({ children }) {
  return (
    <html lang="en">
      <body>
        <header>
          <Link href="/">Harbor</Link>
          <nav><Link href="/trips">Ferries</Link></nav>
        </header>
        <main>{children}</main>
      </body>
    </html>
  );
}
