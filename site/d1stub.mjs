// A D1 database stood in for by node:sqlite, for the site's tests: the
// prepared statement's bind, run, first and all, and the database's batch.
import { DatabaseSync } from "node:sqlite";

export function sqliteBindings(sql, args) {
  const numbered = [...new Set(sql.match(/\?\d+/g) || [])];
  return numbered.length ? [Object.fromEntries(numbered.map((name) => [name, args[Number(name.slice(1)) - 1]]))] : args;
}

export function d1() {
  const db = new DatabaseSync(":memory:");
  const stmt = (sql, args = []) => ({
    bind: (...a) => stmt(sql, a),
    run: async () => {
      const r = db.prepare(sql).run(...sqliteBindings(sql, args));
      return { success: true, meta: { changes: Number(r.changes) } };
    },
    first: async () => db.prepare(sql).get(...sqliteBindings(sql, args)) ?? null,
    all: async () => ({ results: db.prepare(sql).all(...sqliteBindings(sql, args)) }),
    async exec() {
      return /^\s*(SELECT|PRAGMA|.*RETURNING)/is.test(sql) ? this.all() : this.run();
    },
  });
  return {
    raw: db,
    prepare: (sql) => stmt(sql),
    async batch(list) {
      const out = [];
      for (const s of list) out.push(await s.exec());
      return out;
    },
  };
}
