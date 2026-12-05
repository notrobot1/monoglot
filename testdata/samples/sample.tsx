import React from "react";

export function UserList({ users, limit }: Props) {
  const visible = users.filter((u) => u.active);
  if (visible.length > limit) {
    return <p>Too many</p>;
  }
  return <ul>{visible.map((u) => <li key={u.id}>{u.name}</li>)}</ul>;
}
