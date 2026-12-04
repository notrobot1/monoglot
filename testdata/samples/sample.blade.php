@extends('layouts.app')

@section('content')
    @php
        $count = 0;
    @endphp
    @foreach ($users as $user)
        @if ($user->active && $count < $limit)
            <p>{{ $user->name }}</p>
            @php $count += 1; @endphp
        @else
            @continue
        @endif
    @endforeach
@endsection
