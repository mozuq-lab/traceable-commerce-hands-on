"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

import styles from "./Nav.module.css";

// The four learning screens (handson-plan §13).
const NAV_ITEMS = [
  { href: "/", label: "ダッシュボード", testId: "nav-dashboard" },
  { href: "/order", label: "注文作成", testId: "nav-order" },
  { href: "/support", label: "AIサポート", testId: "nav-support" },
  { href: "/labs", label: "Lab Guide", testId: "nav-labs" },
] as const;

export default function Nav() {
  const pathname = usePathname();

  return (
    <nav className={styles.nav}>
      <ul className={styles.list}>
        {NAV_ITEMS.map((item) => {
          const active = pathname === item.href;
          return (
            <li key={item.href}>
              <Link
                href={item.href}
                data-testid={item.testId}
                aria-current={active ? "page" : undefined}
                className={active ? `${styles.link} ${styles.active}` : styles.link}
              >
                {item.label}
              </Link>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
