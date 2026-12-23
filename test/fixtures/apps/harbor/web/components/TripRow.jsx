import Link from "next/link";
export function TripRow({ trip }) {
  return (
    <Link href={`/trips/${trip.id}`} className="trip">
      <b>{trip.departs} to {trip.arrives}</b>
      <span>{trip.vessel}</span>
      <span>€{trip.price}</span>
    </Link>
  );
}
