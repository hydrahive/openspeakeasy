import { stop } from "./server";
export default async function teardown() {
  stop();
}
