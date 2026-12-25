import { TripRow } from "../../components/TripRow";
import { getTrips } from "../../lib";
export default async function Trips() {
  const trips = await getTrips();
  return (<><h1>Split to Hvar</h1>{trips.map((t) => <TripRow key={t.id} trip={t} />)}</>);
}
