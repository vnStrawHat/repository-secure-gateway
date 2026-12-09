import { Search } from "lucide-react";
import { useState, type FormEvent } from "react";
import { useNavigate } from "react-router";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group";
import { searchLink } from "@/features/search/model";

/** The header's search box: Enter opens the search screen with the query. */
export function TopSearch() {
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  function submit(e: FormEvent) {
    e.preventDefault();
    if (!q.trim()) return;
    navigate(searchLink(q));
    setQ("");
  }
  return (
    <form role="search" onSubmit={submit} className="max-sm:hidden">
      <InputGroup className="h-7 w-64">
        <InputGroupAddon>
          <Search />
        </InputGroupAddon>
        <InputGroupInput type="search" aria-label="Search components" placeholder="Search components" value={q} onChange={(e) => setQ(e.target.value)} />
      </InputGroup>
    </form>
  );
}
