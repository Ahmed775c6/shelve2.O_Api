'use client'

import { type FormEvent, useState } from "react";

export default function AuthPage() {
    const [Password, setPassword] = useState('')
    const [Name,setName] = useState("");
    const handleLogin = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();

    }
  return (
    <div className='w-full flex '>
        <form onSubmit={handleLogin} className='w-full flex flex-col gap-3'>

  <header className='w-full p-4 bg-accent dark:bg-background'>
    <h1 className='uppercase' >Shleve Control Center</h1>
<p>Welcome back !</p>
    </header>     

<label htmlFor="username">UserName :</label>
<input type="text" className='' placeholder="u'r user name ..." value={Name} onChange={(event) => setName(event.target.value)} />
<label htmlFor="password">Password : </label>
<input type="password" className="" placeholder="#####" value={Password} onChange={(event) => setPassword(event.target.value)} />
        </form>
      
    </div>
  )
}
