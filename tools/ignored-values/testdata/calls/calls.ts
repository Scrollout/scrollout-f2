// Calls with and without an ignored value. The mark "reported" names each line that the check must report.
// Operators are absent, e.g. "isOn && one()". Oxlint reports each statement with them: no-unused-expressions.

declare function none(): void;
declare function nothing(): undefined;
declare function one(): boolean;
declare function some(): string | undefined;
declare function anything(): any;
declare function unknown(): unknown;
declare function later(): Promise<void>;
declare function laterOrNow(): Promise<void> | undefined;
declare function number(): Promise<number>;
declare function thenable(): PromiseLike<number>;
declare function generic<Result>(give: () => Result): Result;
declare function tag(parts: TemplateStringsArray): number;
declare function stop(): never;
declare const item: { get?: () => number; end?: () => void } | undefined;
declare const isOn: boolean;

export async function calls(list: number[]): Promise<void> {
  none();
  nothing();
  one(); // reported
  some(); // reported
  anything(); // reported
  unknown(); // reported
  (one()); // reported
  one()!; // reported
  one() as unknown; // reported
  one() satisfies boolean; // reported
  new Date(); // reported
  list.push(1); // reported
  tag`x`; // reported
  (() => 1)(); // reported

  await later();
  await laterOrNow();
  await number(); // reported
  await thenable(); // reported
  number(); // reported
  await Promise.all([later()]); // reported

  item?.end?.();
  item?.get?.(); // reported
  generic(() => none());
  generic(() => 1); // reported

  for (one(); isOn; list.pop()) { // reported twice
    none();
  }

  void one();
  void number();
  void await number();
  void later();
  void none(); // reported
  void (isOn ? none() : nothing()); // reported
  void await later(); // reported
  const used = one();
  let value = used;
  value = one();
  if (one() || value) {
    stop();
  }
}
