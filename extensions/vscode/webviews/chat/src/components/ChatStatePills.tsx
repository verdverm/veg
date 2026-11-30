import React from 'react';
import { Badge } from "@/components/ui/badge";
import { Bot, Drama, TerminalSquare } from 'lucide-react';

type ChatStatePillsProps = {
  userInput: any;
  session: any;
};

export const ChatStatePills: React.FC<ChatStatePillsProps> = ({ userInput }) => {
  return (
    <>
      {/* User Settings */}
      {userInput?.agent && (
        <Badge className="text-sky-300 bg-sky-600/50">
          <Bot size={12} />
          {userInput?.agent}
        </Badge>
      )}
      {userInput?.model && (
        <Badge className="text-sky-300 bg-sky-600/50">
          <Drama size={12} />
          {userInput?.model}
        </Badge>
      )}
      {userInput?.environ && (
        <Badge className="text-lime-300/80 bg-lime-600/50">
          <TerminalSquare size={12} />
          {userInput?.environ}
        </Badge>
      )}

    </>
  );
};
