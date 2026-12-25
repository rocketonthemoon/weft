const API = process.env.API_URL || "http://localhost:8080";
export async function getTrips() {
  const r = await fetch(`${API}/trips`, { cache: "no-store" });
  return r.json();
}
