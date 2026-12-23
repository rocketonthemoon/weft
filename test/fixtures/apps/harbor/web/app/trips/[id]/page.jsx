import Link from "next/link";
import { Seats } from "../../../components/Seats";
import { getTrips } from "../../../lib";
export default async function Trip({ params }) {
  const { id } = await params;
  const trip = (await getTrips()).find((t) => t.id === id);
  if (!trip) return <h1>No such trip</h1>;
  return (<><h1>{trip.departs} to Hvar</h1><Seats price={trip.price} /><Link href="/checkout">Continue to payment</Link></>);
}
